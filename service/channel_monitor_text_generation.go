package service

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// Context correction belongs to text generation, not to every streaming API.
// In particular Chat/Responses/Gemini can also request image or audio output.
func channelMonitorTextGeneration(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	switch info.RelayMode {
	case relayconstant.RelayModeChatCompletions, relayconstant.RelayModeCompletions,
		relayconstant.RelayModeResponses, relayconstant.RelayModeGemini,
		relayconstant.RelayModeUnknown: // Native Messages uses the request DTO below.
	default:
		return false
	}
	switch request := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		if request == nil || len(request.Audio) > 0 && string(request.Audio) != "null" {
			return false
		}
		if len(request.Modalities) > 0 {
			var modalities []string
			if err := common.Unmarshal(request.Modalities, &modalities); err != nil {
				return false
			}
			for _, modality := range modalities {
				if !strings.EqualFold(modality, "text") {
					return false
				}
			}
		}
		for _, tool := range request.Tools {
			if tool.Type != "function" && tool.Type != "custom" {
				return false
			}
		}
		return true
	case *dto.ClaudeRequest:
		return request != nil
	case *dto.OpenAIResponsesRequest:
		if request == nil {
			return false
		}
		var tools []struct {
			Type string `json:"type"`
		}
		if len(request.Tools) > 0 {
			if err := common.Unmarshal(request.Tools, &tools); err != nil {
				return false
			}
		}
		for _, tool := range tools {
			// Server-side generation tools have their own latency semantics.
			if tool.Type != "function" && tool.Type != "custom" {
				return false
			}
		}
		return true
	case *dto.GeminiChatRequest:
		if request == nil || len(request.Requests) > 0 {
			return false
		}
		for _, modality := range request.GenerationConfig.ResponseModalities {
			if !strings.EqualFold(modality, "text") {
				return false
			}
		}
		return true
	default:
		return false
	}
}
