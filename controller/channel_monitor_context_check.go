package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetChannelMonitorContextCheck(c *gin.Context) {
	var filter service.ChannelContextCheckFilter
	if id := c.Query("channel_id"); id != "" {
		var err error
		filter.ChannelID, err = strconv.Atoi(id)
		filter.Model = c.Query("model")
		filter.Protocol = c.Query("protocol")
		filter.Result = c.Query("result")
		switch filter.Result {
		case "", "anomaly", "attribution", "estimate", "output", "inconclusive", "all":
		default:
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "检测结果筛选条件无效"})
			return
		}
		if err != nil || filter.ChannelID <= 0 || len(filter.Model) > 256 ||
			filter.Protocol != "responses" && filter.Protocol != "chat_completions" && filter.Protocol != "claude_messages" {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "渠道或协议筛选条件无效"})
			return
		}
	}
	report, err := service.GetChannelContextCheckReport(c.Request.Context(), filter)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, report)
}

func SaveChannelMonitorContextCheck(c *gin.Context) {
	var config service.ChannelContextCheckConfig
	if err := common.DecodeJsonBody(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10), &config); err != nil || !config.Valid() {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "窗口须为 1–60 分钟，检查次数 1–20，异常次数 1–100，保留天数 1–30"})
		return
	}
	if err := service.SaveChannelContextCheckConfig(c.Request.Context(), config); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordOperationAuditLog(c.GetInt("id"), c.GetInt("role"), "更新上下文用量检测设置", c.ClientIP(),
		"channel_context_check_settings", map[string]any{"enabled": config.Enabled, "window_minutes": config.WindowMinutes,
			"max_checks": config.MaxChecks, "anomaly_count": config.AnomalyCount, "retention_days": config.RetentionDays}, auditOperatorInfo(c), nil, c)
	common.ApiSuccess(c, config)
}
