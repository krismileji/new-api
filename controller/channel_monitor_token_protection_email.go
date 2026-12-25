package controller

import (
	"fmt"
	"html"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

var tokenAutoDisableMailSlots = make(chan struct{}, 16)

func notifyTokenAutoDisable(record model.TokenAutoDisableRecord) {
	config := getChannelMonitorEmailConfig()
	if !config.Enabled || config.Receiver == "" ||
		!channelMonitorEmailNotificationTypeEnabled(config.NotificationTypes, channelMonitorEmailTypeAPIKeyAutoDisabled) {
		return
	}
	// A slow mail provider must not delay revocation or create unbounded work.
	select {
	case tokenAutoDisableMailSlots <- struct{}{}:
	default:
		common.SysError(fmt.Sprintf("API Key 自动禁用通知发送繁忙，已跳过 token_id=%d", record.TokenId))
		return
	}
	go func() {
		defer func() {
			<-tokenAutoDisableMailSlots
			if recover() != nil {
				common.SysError(fmt.Sprintf("API Key 自动禁用通知发送异常 token_id=%d", record.TokenId))
			}
		}()
		subject, content := buildChannelRatioMonitorNotificationEmail(
			nil, nil, nil, nil, nil, channelRatioMonitorTaskResult{}, nil, tokenAutoDisableEmailSection(record),
		)
		if err := common.SendEmail(subject, config.Receiver, content); err != nil {
			common.SysError(fmt.Sprintf("API Key 自动禁用通知发送失败 token_id=%d", record.TokenId))
		}
	}()
}

func tokenAutoDisableEmailSection(record model.TokenAutoDisableRecord) channelMonitorNotificationEmailSection {
	// Only include identifiers and the rule label. Key names and error messages
	// may contain user input, credentials or excerpts from a conversation.
	return channelMonitorNotificationEmailSection{
		Summary: fmt.Sprintf("API Key 自动禁用（#%d）", record.TokenId),
		HTML: fmt.Sprintf(
			"<h3>API Key 自动禁用</h3>"+
				"<p>用户 #%d 的 API Key #%d 已被自动禁用，系统已通知取消 %d 个在途请求。</p>"+
				"<p>触发时间：%s<br>触发渠道：#%d（上游 HTTP %d）<br>命中规则：%s</p>"+
				"<p>请前往「渠道监控 → API Key 自动禁用 → 禁用记录」查看触发请求，确认是否需要解除禁用。</p>",
			record.UserId, record.TokenId, record.CanceledRequests,
			time.Unix(record.CreatedAt, 0).Format("2006-01-02 15:04:05 UTC-07:00"), record.ChannelId, record.UpstreamStatus,
			html.EscapeString(service.MaskTokenProtectionText(record.RuleName)),
		),
	}
}
