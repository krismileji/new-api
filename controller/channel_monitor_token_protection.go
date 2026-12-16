package controller

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

var tokenProtectionRecordID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,36}$`)

func GetTokenProtectionSettings(c *gin.Context) {
	settings, err := service.TokenAutoDisableSettingsSnapshot()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, settings)
}

func SaveTokenProtectionSettings(c *gin.Context) {
	var request service.TokenAutoDisableSettings
	if err := common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10), &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "API Key 自动禁用配置无效或过大"})
		return
	}
	settings, err := service.SaveTokenAutoDisableSettings(c.Request.Context(), request)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrTokenAutoDisableConflict) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	model.RecordOperationAuditLog(c.GetInt("id"), c.GetInt("role"), "更新 API Key 自动禁用规则", c.ClientIP(), "token_auto_disable_settings",
		map[string]any{
			"revision": settings.Revision, "enabled": settings.Enabled, "rule_count": len(settings.Rules),
			"capture_retention_days": settings.CaptureRetentionDays, "capture_max_body_kb": settings.CaptureMaxBodyKB, "capture_raw": settings.CaptureRaw,
		}, auditOperatorInfo(c), nil, c)
	common.ApiSuccess(c, settings)
}

func ListTokenProtectionRecords(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 1000000 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "页码无效"})
		return
	}
	records, total, err := model.ListTokenAutoDisables(c.Request.Context(), (page-1)*20, 20)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if records == nil {
		records = []model.TokenAutoDisableRecord{}
	}
	common.ApiSuccess(c, gin.H{"records": records, "total": total, "pending": service.PendingTokenAutoDisables()})
}

func GetTokenProtectionCapture(c *gin.Context) {
	id := c.Param("id")
	if !tokenProtectionRecordID.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "禁用记录编号无效"})
		return
	}
	capture, err := service.GetTokenProtectionCapture(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "暂时无法读取触发请求，请检查 Redis 是否可用"})
		return
	}
	if capture != nil {
		model.RecordOperationAuditLog(c.GetInt("id"), c.GetInt("role"), "查看 API Key 自动禁用触发请求", c.ClientIP(), "token_auto_disable_capture",
			map[string]any{"record_id": id}, auditOperatorInfo(c), nil, c)
	}
	common.ApiSuccess(c, capture)
}

func ReviewTokenProtection(c *gin.Context) {
	id := c.Param("id")
	if !tokenProtectionRecordID.MatchString(id) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "禁用记录编号无效"})
		return
	}
	var request struct {
		Status   string `json:"review_status"`
		Note     string `json:"review_note"`
		Revision *int64 `json:"review_revision"`
	}
	if err := common.DecodeJsonBody(http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10), &request); err != nil || request.Revision == nil || *request.Revision < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "审核内容或修订号无效"})
		return
	}
	if request.Status != "pending" && request.Status != "false_positive" && request.Status != "confirmed" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "判定状态无效"})
		return
	}
	note := strings.TrimSpace(request.Note)
	masked := service.MaskTokenProtectionText(note)
	if strings.ContainsRune(note, '\x00') || utf8.RuneCountInString(note) > 500 || utf8.RuneCountInString(masked) > 500 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "审核备注不能包含空字符，脱敏前后均不得超过 500 个字符"})
		return
	}
	err := model.ReviewTokenAutoDisable(c.Request.Context(), id, request.Status, masked, c.GetInt("id"), *request.Revision)
	if errors.Is(err, model.ErrTokenAutoDisableConflict) {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "保存审核结果失败"})
		return
	}
	model.RecordOperationAuditLog(c.GetInt("id"), c.GetInt("role"), "审核 API Key 自动禁用记录", c.ClientIP(), "token_auto_disable_review",
		map[string]any{"record_id": id, "review_status": request.Status}, auditOperatorInfo(c), nil, c)
	common.ApiSuccess(c, nil)
}

func ReleaseTokenProtection(c *gin.Context) {
	if err := service.ReleaseTokenProtection(c.Request.Context(), c.Param("id"), c.GetInt("id")); err != nil {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
		return
	}
	model.RecordOperationAuditLog(c.GetInt("id"), c.GetInt("role"), "解除 API Key 自动禁用", c.ClientIP(), "token_auto_disable_release",
		map[string]interface{}{"record_id": c.Param("id")}, auditOperatorInfo(c), nil, c)
	common.ApiSuccess(c, nil)
}
