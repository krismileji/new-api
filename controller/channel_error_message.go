package controller

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// The whitelist bypasses custom rules only. User-facing overrides, including
// those saved for user logs, still mask the channel's upstream addresses.
func resolveRelayUserVisibleErrorMessage(c *gin.Context, raw string, errorCode string, statusCode int) (string, bool) {
	visibleMessage := raw
	if service.ShouldBypassErrorMessageHandling(errorCode, statusCode) {
		if strings.TrimSpace(raw) == "" {
			return "", false
		}
	} else {
		mapped, matched := service.ResolveUserErrorMessage(service.GetConfiguredErrorMessageMapping(), errorCode, statusCode)
		if matched {
			visibleMessage = mapped
		}
		if masked, found := service.ResolveConfiguredErrorMessage(visibleMessage); found {
			visibleMessage = masked
		} else if !matched {
			return "", false
		}
	}
	return common.MaskSensitiveInfo(visibleMessage, common.UpstreamAddresses(c)...), true
}
