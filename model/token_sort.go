package model

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type TokenSort struct {
	By   string
	Desc bool
}

func ParseTokenSort(by, order string) (TokenSort, error) {
	if by == "" {
		by = "custom"
	}
	switch by {
	case "custom", "id", "name", "status", "created_time", "accessed_time", "expired_time":
	default:
		return TokenSort{}, errors.New("不支持的密钥排序字段")
	}
	if order == "" {
		order = "desc"
	}
	if order != "asc" && order != "desc" {
		return TokenSort{}, errors.New("排序方向必须为 asc 或 desc")
	}
	return TokenSort{By: by, Desc: by != "custom" && order == "desc"}, nil
}

func tokenOrder(query *gorm.DB, sorts []TokenSort) *gorm.DB {
	sort := TokenSort{By: "custom"}
	if len(sorts) > 0 {
		sort = sorts[0]
	}
	// Validate here too: model callers cannot inject SQL through a column name.
	order := "asc"
	if sort.Desc {
		order = "desc"
	}
	validated, err := ParseTokenSort(sort.By, order)
	if err != nil {
		return query.Order("id desc")
	}
	if validated.By == "custom" {
		return query.Order("CASE WHEN display_order > 0 THEN 0 ELSE 1 END ASC").Order("COALESCE(display_order, 0) ASC").Order("id desc")
	}
	if validated.By == "expired_time" {
		// Never-expiring keys stay last in either direction on every dialect.
		query = query.Order("CASE WHEN expired_time = -1 THEN 1 ELSE 0 END ASC")
	}
	query = query.Order(clause.OrderByColumn{Column: clause.Column{Name: validated.By}, Desc: validated.Desc})
	if validated.By != "id" {
		query = query.Order("id desc")
	}
	return query
}
