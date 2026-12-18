package middleware

import (
	"fmt"

	"github.com/QuantumNous/new-api/dto"
)

func channelCapabilityMessage(kind dto.ChannelFilterKind, path, group, modelName string, pinned bool) string {
	switch {
	case kind == dto.FilterNonStreamingRequest:
		if pinned {
			return "当前指定的渠道不支持非流式请求，请改用流式请求。"
		}
		return fmt.Sprintf("分组 %s 下模型 %s 暂不支持非流式请求，请改用流式请求。", group, modelName)
	case kind == dto.FilterRequestPath && path == "/v1/alpha/search":
		if pinned {
			return "当前指定的渠道不支持 Codex 独立联网搜索（/v1/alpha/search）。"
		}
		return fmt.Sprintf("分组 %s 下模型 %s 暂不支持 Codex 独立联网搜索（/v1/alpha/search）。", group, modelName)
	default:
		return ""
	}
}
