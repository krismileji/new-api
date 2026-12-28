package model

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrChannelMonitorWalletInsufficient = errors.New("钱包预扣额度不足")
	ErrChannelMonitorTokenInsufficient  = errors.New("令牌预扣额度不足")
)

// A zero wallet reservation validates both balances through commit but never
// writes either one. Concurrent validations can share the rows with each other.
func lockReservationBalance(tx *gorm.DB, amount int) *gorm.DB {
	if amount == 0 && !common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		return tx.Clauses(clause.Locking{Strength: "SHARE"})
	}
	return lockForUpdate(tx)
}

func reserveChannelMonitorWallet(tx *gorm.DB, userID, amount int, requireAvailable bool) error {
	if amount < 0 || amount > common.MaxQuota {
		return errors.New("钱包预扣额度无效")
	}
	if amount > 0 && requireAvailable {
		// A successful debit owns the row until commit. Check both bounds
		// in the UPDATE so concurrent requests cannot spend the same balance.
		maxBefore := min(int64(math.MaxInt), int64(common.MaxWalletQuota)+int64(amount))
		debit := tx.Model(&User{}).Where("id = ? AND quota BETWEEN ? AND ?", userID, amount, maxBefore).
			Update("quota", gorm.Expr("quota - ?", amount))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected == 1 {
			return queueChannelMonitorFundingCacheRepair(tx, getUserCacheKey(userID))
		}
		// Distinguish insufficient funds, a missing user, and an invalid
		// balance. Recheck under lock in case a concurrent top-up succeeded.
	}
	var user User
	if err := lockReservationBalance(tx, amount).Select("id", "quota").First(&user, userID).Error; err != nil {
		return err
	}
	if requireAvailable && user.Quota < amount {
		return ErrChannelMonitorWalletInsufficient
	}
	return applyLockedWalletDelta(tx, &user, amount)
}

// ReserveChannelMonitorIncome persists actual reserved funds, not final usage.
// Recovery deliberately ignores reserved rows. An interrupted request requires
// an operator's evidence; it must never become an automatic refund or charge.
func ReserveChannelMonitorIncome(ctx context.Context, record *ChannelMonitorIncome, requestID string) (*SubscriptionPreConsumeResult, error) {
	if record == nil || record.ID != 0 || record.UserID <= 0 || record.ChannelID <= 0 ||
		record.SettlementKey != ChannelMonitorIncomeKey(requestID, "request") || requestID == "" ||
		len(requestID) > 64 || len(record.APIKeyKey) > 64 || len(record.APIKeyName) > 255 ||
		len(record.ModelName) > 255 || len(record.GroupName) > 255 || len(record.QuotaPerUnit) > 64 || len(record.CostEventID) > 64 ||
		record.FundingTokenID < 0 || (record.BillingSource != "wallet" && record.BillingSource != "subscription") {
		return nil, errors.New("预扣收入记录无效")
	}
	amount, err := ChannelMonitorIncomeAmount(record.Quota, record.QuotaPerUnit, "1")
	if err != nil {
		return nil, err
	}
	record.IncomeNanoCNY, record.USDToCNY, record.Status = amount, "1", "reserved"
	record.ModelKey = ChannelMonitorDailyCostModelKey(record.ModelName)
	record.CreatedAt = time.Now().Unix()
	record.UpdatedAt, record.DayStart = record.CreatedAt, ChannelDailyCostDayStart(record.CreatedAt)
	var tokenKey string
	var attempted bool
	// Release the batch locks before waiting on Redis, even on a lost COMMIT
	// reply. Cache repair intents commit with the corresponding debits.
	defer func() {
		if attempted {
			invalidateChannelMonitorFundingCache(record.UserID, record.BillingSource, tokenKey, int(record.Quota))
		}
	}()
	if common.BatchUpdateEnabled {
		// Only wallet debits on row-locking databases can share the batch
		// locks. Keep subscription selection and SQLite writers serialized
		// as before. Refund transfers and new debits wait until commit.
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			batchFlushMu.RLock()
			defer batchFlushMu.RUnlock()
		}
		userLock, tokenLock := userQuotaBatchMutationLock.RLocker(), tokenQuotaBatchMutationLock.RLocker()
		if record.BillingSource == taskBillingSubscriptionSource || common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			userLock, tokenLock = &userQuotaBatchMutationLock, &tokenQuotaBatchMutationLock
		}
		userLock.Lock()
		defer userLock.Unlock()
		tokenLock.Lock()
		defer tokenLock.Unlock()
		// A legacy batch must be flushed before consuming its DB balance.
		userRow := batchRow{BatchUpdateTypeUserQuota, record.UserID}
		tokenRow := batchRow{BatchUpdateTypeTokenQuota, record.FundingTokenID}
		batchUpdateMu.Lock()
		pending := batchUpdateStores[userRow].quota != 0 || batchUpdateStores[tokenRow].quota != 0 ||
			writingBatch[userRow].quota != 0 || writingBatch[tokenRow].quota != 0
		batchUpdateMu.Unlock()
		if pending {
			return nil, errors.New("预扣前仍有额度批次待落库，请稍后重试")
		}
	}
	var subscription *SubscriptionPreConsumeResult
	var now int64
	if record.BillingSource == taskBillingSubscriptionSource {
		now = GetDBTimestamp()
	}
	attempted = true
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Plain INSERT rejects a duplicate request before any debit. A caller
		// must not execute the upstream request again using an old reservation.
		if err := tx.Create(record).Error; err != nil {
			return err
		}
		if record.BillingSource == "subscription" {
			var err error
			subscription, err = preConsumeUserSubscription(tx, requestID, record.UserID, record.Quota, now, true)
			if err != nil {
				return err
			}
			record.FundingSubscriptionID = subscription.UserSubscriptionId
			var sub UserSubscription
			if err := tx.First(&sub, subscription.UserSubscriptionId).Error; err != nil {
				return err
			}
			record.SubscriptionPeriod = &sub.LastResetTime
			record.SubscriptionReserved = record.Quota
			if err := tx.Model(record).Updates(map[string]any{
				"funding_subscription_id": record.FundingSubscriptionID,
				"subscription_period":     sub.LastResetTime, "subscription_reserved": record.Quota,
			}).Error; err != nil {
				return err
			}
		} else if err := reserveChannelMonitorWallet(tx, record.UserID, int(record.Quota), true); err != nil {
			return err
		}
		if record.FundingTokenID > 0 {
			var token Token
			if err := lockReservationBalance(tx, int(record.Quota)).Select("id", "user_id", "key", "remain_quota", "used_quota", "unlimited_quota").First(&token, record.FundingTokenID).Error; err != nil {
				return err
			}
			if token.UserId != record.UserID || !token.UnlimitedQuota && int64(token.RemainQuota) < record.Quota {
				return ErrChannelMonitorTokenInsufficient
			}
			var err error
			tokenKey, err = applyLockedTokenDelta(tx, &token, int(record.Quota))
			return err
		}
		return nil
	})
	if err != nil {
		// Even a lost COMMIT reply returns an error and stops upstream work.
		// If committed, the reserved row remains available for manual review.
		return nil, err
	}
	return subscription, nil
}

// AdjustChannelMonitorReservation handles live-request reserve increases.
// Neither this function nor its caller is a recovery
// worker: an orphaned reservation is never adjusted automatically.
func AdjustChannelMonitorReservation(ctx context.Context, key string, userID, expected, target int, requireAvailable bool) error {
	if expected < 0 || expected > common.MaxQuota || target < expected || target > common.MaxQuota {
		return errors.New("预扣调整额度无效")
	}
	var saved ChannelMonitorIncome
	var tokenKey string
	commitAttempted := false
	delta := target - expected
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("settlement_key = ?", key).First(&saved).Error; err != nil {
			return err
		}
		if saved.UserID != userID || saved.Status != "reserved" || saved.Quota != int64(expected) {
			return errors.New("预扣记录已改变，请核对后处理")
		}
		if delta > 0 && saved.BillingSource == taskBillingSubscriptionSource {
			var sub UserSubscription
			if err := lockForUpdate(tx).First(&sub, saved.FundingSubscriptionID).Error; err != nil {
				return err
			}
			if saved.SubscriptionPeriod == nil {
				// Older reservations cannot safely infer cross-period supplements.
				if sub.LastResetTime > saved.CreatedAt {
					return errors.New("旧版订阅预扣缺少周期证据，请先核对")
				}
				saved.SubscriptionPeriod = &sub.LastResetTime
				saved.SubscriptionReserved = saved.Quota
			}
			if *saved.SubscriptionPeriod != sub.LastResetTime {
				saved.SubscriptionReserved = 0
			}
			saved.SubscriptionPeriod = &sub.LastResetTime
			saved.SubscriptionReserved += int64(delta)
			task := Task{UserId: userID, PrivateData: TaskPrivateData{BillingSource: saved.BillingSource, SubscriptionId: saved.FundingSubscriptionID}}
			if err := applyTaskFundingDelta(tx, &task, delta); err != nil {
				return err
			}
		} else if delta > 0 {
			if err := reserveChannelMonitorWallet(tx, userID, delta, requireAvailable); err != nil {
				return err
			}
		}
		if delta > 0 && saved.FundingTokenID > 0 {
			var token Token
			if err := lockForUpdate(tx).Select("id", "key", "remain_quota", "used_quota", "unlimited_quota").First(&token, saved.FundingTokenID).Error; err != nil {
				return err
			}
			if !token.UnlimitedQuota && token.RemainQuota < delta {
				return ErrChannelMonitorTokenInsufficient
			}
			var err error
			tokenKey, err = applyLockedTokenDelta(tx, &token, delta)
			if err != nil {
				return err
			}
		}
		amount, err := ChannelMonitorIncomeAmount(int64(target), saved.QuotaPerUnit, "1")
		if err != nil {
			return err
		}
		updates := map[string]any{"quota": target, "income_nano_cny": amount, "updated_at": time.Now().Unix()}
		if saved.SubscriptionPeriod != nil {
			updates["subscription_period"] = *saved.SubscriptionPeriod
			updates["subscription_reserved"] = saved.SubscriptionReserved
		}
		if err := tx.Model(&saved).Updates(updates).Error; err != nil {
			return err
		}
		commitAttempted = true
		return nil
	})
	invalidateChannelMonitorFundingCache(saved.UserID, saved.BillingSource, tokenKey, delta)
	if err != nil {
		if commitAttempted {
			return errors.Join(ErrTaskBillingCommitUncertain, err)
		}
		return err // No blind retry of an uncertain commit.
	}
	return nil
}

func invalidateChannelMonitorFundingCache(userID int, source, tokenKey string, delta int) {
	if !common.RedisEnabled || common.RDB == nil || delta == 0 {
		return
	}
	// The DB is authoritative. Invalidate even after an uncertain COMMIT;
	// applying a delta could double-count a cache hydrated after that commit.
	var keys []string
	if source != taskBillingSubscriptionSource && userID > 0 {
		keys = append(keys, getUserCacheKey(userID))
	}
	if tokenKey != "" {
		keys = append(keys, getTokenCacheKey(tokenKey))
	}
	if len(keys) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := invalidateFundingCacheKeys(ctx, common.RDB, keys); err != nil {
		common.SysError("清理结算余额缓存失败: " + err.Error())
	}
}
