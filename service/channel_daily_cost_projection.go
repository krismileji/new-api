package service

import (
	"context"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/go-redis/redis/v8"
)

const channelDailyCostProjectionRecoveryInterval = 5 * time.Second

// applyChannelDailyCostOutboxProjection is shared by immediate Stream delivery
// and database recovery. Historical rows stay in the ledger and must not
// recreate expired Redis day hashes when an old Stream message is replayed.
func applyChannelDailyCostOutboxProjection(ctx context.Context, client *redis.Client, records []model.ChannelDailyCostOutbox, confirmations chan<- int64) error {
	retainedFrom := model.ChannelDailyCostDayStart(time.Now().Unix()) - 24*60*60
	rows := make([]model.ChannelDailyCostOutbox, 0, len(records))
	ids := make([]int64, 0, len(records))
	for _, row := range records {
		if row.RedisProjectedAt != 0 || row.OccurredAt < retainedFrom {
			continue
		}
		rows = append(rows, row)
		ids = append(ids, row.Id)
	}
	if len(rows) == 0 {
		return nil
	}
	// Bound the entire batch even when it spans multiple missing day keys.
	batchCtx, batchCancel := context.WithTimeout(ctx, channelDailyCostRebuildTimeout+channelDailyCostOutboxDBOperationTimeout)
	defer batchCancel()
	if err := projectChannelDailyCostOutboxRows(batchCtx, client, rows); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(batchCtx, channelDailyCostOutboxDBOperationTimeout)
	defer cancel()
	if err := reconcileChannelBalanceCostEvents(ctx, client, rows); err != nil {
		return err
	}
	// Only the completion marker can wait. If the worker is writing a
	// previous batch, keep the original synchronous path without queuing.
	if confirmations != nil && len(ids) == 1 {
		select {
		case confirmations <- ids[0]:
			return nil
		default:
		}
	}
	return model.MarkChannelDailyCostProjectionsApplied(ctx, ids, time.Now().Unix())
}

// The consumer closes the channel on shutdown. Flush the last batch even
// after cancellation. A crash leaves durable, replayable rows marked pending.
func (runtime *ChannelDailyCostOutboxRuntime) runProjectionConfirmations(window time.Duration) {
	const batchSize = 16
	for first := range runtime.projectionAckIDs {
		ids := make([]int64, 1, batchSize)
		ids[0] = first
		timer := time.NewTimer(window)
	collect:
		for len(ids) < batchSize {
			select {
			case id, ok := <-runtime.projectionAckIDs:
				if !ok {
					break collect
				}
				ids = append(ids, id)
			case <-timer.C:
				break collect
			}
		}
		timer.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), channelDailyCostOutboxDBOperationTimeout)
		err := model.MarkChannelDailyCostProjectionsApplied(ctx, ids, time.Now().Unix())
		cancel()
		if err != nil {
			runtime.projectionRetry.Store(true)
			common.SysError("渠道成本投影批量确认失败，将补偿重试: " + err.Error())
		}
	}
}

// recoverRedisCostProjections drains a bounded amount of committed work that
// missed immediate delivery, including direct database writes and task cost
// corrections. Pending=true requests an earlier follow-up for a full batch.
func (runtime *ChannelDailyCostOutboxRuntime) recoverRedisCostProjections(ctx context.Context) (pending bool, err error) {
	deadline := time.Now().Add(2 * time.Second)
	for ctx.Err() == nil {
		opCtx, cancel := context.WithTimeout(ctx, channelDailyCostOutboxDBOperationTimeout)
		rows, err := model.PendingChannelDailyCostProjections(opCtx, channelDailyCostOutboxBatchSize)
		cancel()
		if err == nil {
			err = applyChannelDailyCostOutboxProjection(ctx, runtime.redisClient, rows, nil)
		}
		if err != nil {
			return true, err
		}
		if len(rows) < channelDailyCostOutboxBatchSize {
			return false, nil
		}
		if time.Now().After(deadline) {
			return true, nil
		}
	}
	return true, ctx.Err()
}
