package model

import (
	"errors"
	"strings"

	"gorm.io/gorm"
)

const MaxTokenDisplayOrderCount = 10000

// TokenDisplayItem deliberately excludes credentials and other token settings.
type TokenDisplayItem struct {
	Id   int    `json:"id"`
	Name string `json:"name"`
}

func GetTokenDisplayOrder(userID int) ([]TokenDisplayItem, error) {
	items := make([]TokenDisplayItem, 0)
	err := tokenOrder(DB.Model(&Token{}).Where("user_id = ?", userID), nil).
		Select("id", "name").Limit(MaxTokenDisplayOrderCount + 1).Find(&items).Error
	if err != nil {
		return nil, err
	}
	if len(items) > MaxTokenDisplayOrderCount {
		return nil, errors.New("密钥数量超过自定义排序上限（10000 个）")
	}
	return items, nil
}

func UpdateTokenDisplayOrder(userID int, ids []int) error {
	if userID <= 0 || len(ids) > MaxTokenDisplayOrderCount {
		return errors.New("自定义排序参数无效或密钥数量超过上限")
	}
	seen := make(map[int]bool, len(ids))
	var expression strings.Builder
	expression.WriteString("CASE id")
	values := make([]any, 0, len(ids)*2)
	for index, id := range ids {
		if id <= 0 || seen[id] {
			return errors.New("密钥 ID 必须为正整数且不能重复")
		}
		seen[id] = true
		expression.WriteString(" WHEN ? THEN ?")
		values = append(values, id, index+1)
	}
	expression.WriteString(" ELSE 0 END")
	return DB.Transaction(func(tx *gorm.DB) error {
		var ownedIDs []int
		// Lock in ID order so concurrent reorders serialize without lock inversion.
		if err := lockForUpdate(tx.Model(&Token{}).Where("user_id = ?", userID)).
			Order("id").Limit(MaxTokenDisplayOrderCount+1).Pluck("id", &ownedIDs).Error; err != nil {
			return err
		}
		if len(ownedIDs) != len(ids) {
			return errors.New("密钥列表已变化或包含不可访问的密钥，请重新打开排序")
		}
		for _, id := range ownedIDs {
			if !seen[id] {
				return errors.New("密钥列表已变化或包含不可访问的密钥，请重新打开排序")
			}
		}
		if len(ids) == 0 {
			return nil
		}
		return tx.Model(&Token{}).Where("user_id = ?", userID).
			Update("display_order", gorm.Expr(expression.String(), values...)).Error
	})
}
