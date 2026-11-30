package controller

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// GetTokenConcurrency only exposes live counts for keys owned by the caller.
func GetTokenConcurrency(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	parts := strings.Split(c.Query("ids"), ",")
	if len(parts) > 100 {
		common.ApiError(c, errors.New("一次最多查询 100 个密钥"))
		return
	}
	ids := make([]int, 0, len(parts))
	seen := make(map[int]bool)
	for _, part := range parts {
		id, err := strconv.Atoi(part)
		if err != nil || id <= 0 {
			common.ApiError(c, errors.New("密钥编号无效"))
			return
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	var owned []int
	if err := model.DB.WithContext(c.Request.Context()).Model(&model.Token{}).
		Where("user_id = ? AND id IN ?", c.GetInt("id"), ids).Pluck("id", &owned).Error; err != nil {
		common.ApiError(c, errors.New("查询密钥失败"))
		return
	}
	if len(owned) != len(ids) {
		common.ApiError(c, errors.New("密钥不存在或无权访问"))
		return
	}
	counts, err := service.GetTokenConcurrency(c.Request.Context(), owned)
	if err != nil {
		common.ApiError(c, errors.New("并发统计暂不可用"))
		return
	}
	scope := "instance"
	if common.RedisEnabled {
		scope = "cluster"
	}
	common.ApiSuccess(c, gin.H{"counts": counts, "sampled_at": time.Now().UnixMilli(), "scope": scope})
}
