package openai

import (
	"fmt"
	"io"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
)

func normalizeModelCapacityError(apiErr *types.NewAPIError) *types.NewAPIError {
	if types.IsModelCapacityError(apiErr) && apiErr.StatusCode >= http.StatusOK && apiErr.StatusCode < http.StatusMultipleChoices {
		apiErr.StatusCode = http.StatusServiceUnavailable
	}
	return apiErr
}

// Only a fully decoded response can establish a terminal status. A response
// may carry both a cancellation status and a typed upstream error.
func decodeResponsesResponse(info *relaycommon.RelayInfo, statusCode int, body []byte) (*dto.OpenAIResponsesResponse, *types.NewAPIError) {
	var response dto.OpenAIResponsesResponse
	if err := common.Unmarshal(body, &response); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if upstream := response.GetOpenAIError(); upstream != nil && (upstream.Type != "" || upstream.Message != "" || upstream.Code != nil) {
		// A failed generation can carry a native {code, message} detail and
		// billable usage. Keep standalone errors and capacity failures retryable
		// under the normal error policy.
		apiErr := types.WithOpenAIError(*upstream, statusCode)
		if upstream.Type != "" || response.StatusString() != "failed" || types.IsModelCapacityError(apiErr) {
			return &response, normalizeModelCapacityError(apiErr)
		}
	}
	service.ObserveResponsesJSON(info, &response, body)
	return &response, nil
}

func OaiResponsesHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	// read response body
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	normalizedBody, normalizeErr := dto.NormalizeResponsesJSON(responseBody)
	if normalizeErr != nil {
		logger.LogWarn(c, "responses compatibility normalization skipped: "+normalizeErr.Error())
	} else {
		responseBody = normalizedBody
	}
	responsesResponse, apiErr := decodeResponsesResponse(info, resp.StatusCode, responseBody)
	if apiErr != nil {
		return nil, apiErr
	}
	observeResponsesJSONStatus(c, responsesResponse.Status)
	responseBody = rewriteSGLangResponsesCreatedAt(info, responseBody, "created_at", responsesResponse.CreatedAt)
	service.RecordResponsesChannelContextCheck(c, responsesResponse, responseBody, "usage")

	// Retry on the reported output count even when settlement estimated it.
	usage := info.Generation.Usage
	if info.RetryEmptyResponse && !c.Writer.Written() && responsesResponse.FailureType() == "" &&
		(responsesResponse.Usage == nil || responsesResponse.Usage.OutputTokens == 0) {
		info.CompleteEmptyResponse = func() *types.NewAPIError {
			service.IOCopyBytesGracefully(c, resp, responseBody)
			return nil
		}
		return usage, newEmptyResponseError()
	}
	service.IOCopyBytesGracefully(c, resp, responseBody)
	return usage, nil
}

func OaiResponsesStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		logger.LogError(c, common.LogText("invalid response or response body"))
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}

	defer service.CloseResponseBodyGracefully(resp)

	accumulator := service.NewResponsesUsageAccumulator(info)
	var streamErr *types.NewAPIError
	var pending []responsesStreamFrame
	bufferForRetry := info.RetryEmptyResponse
	if info.RetryEmptyResponse {
		info.DisablePing = true
	}
	var emptyCompletion bool

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		normalizedData, normalizeErr := dto.NormalizeResponsesJSON(common.StringToByteSlice(data))
		if normalizeErr != nil {
			logger.LogWarn(c, "responses compatibility normalization skipped: "+normalizeErr.Error())
		} else if string(normalizedData) != data {
			data = string(normalizedData)
		}
		streamResponse, err := accumulator.Decode(data)
		if err != nil {
			logger.LogError(c, common.LogText("failed to unmarshal stream response: %s", err.Error()))
			sr.Error(err)
			return
		}
		if streamResponse.Type == "response.failed" && streamResponse.Response != nil {
			if oaiError := streamResponse.Response.GetOpenAIError(); oaiError != nil && (oaiError.Type != "" || oaiError.Message != "" || oaiError.Code != nil) {
				candidate := normalizeModelCapacityError(types.WithOpenAIError(*oaiError, resp.StatusCode))
				if types.IsModelCapacityError(candidate) {
					streamErr = candidate
					sr.Stop(candidate)
					return
				}
			}
		}
		if streamResponse.Response != nil && info.GetChannelType() == constant.ChannelTypeSGLang {
			data = string(rewriteSGLangResponsesCreatedAt(info, []byte(data), "response.created_at", streamResponse.Response.CreatedAt))
		}
		completed := (streamResponse.Type == "response.completed" || streamResponse.Type == "response.done") &&
			streamResponse.Response != nil && info.StreamStatus.ResponseOutcome() == string(relaycommon.ResponseOutcomeCompleted)
		if completed {
			service.RecordResponsesChannelContextCheck(c, streamResponse.Response, common.StringToByteSlice(data), "response.usage")
		}
		if bufferForRetry {
			pending = append(pending, responsesStreamFrame{kind: streamResponse.Type, data: data})
			if streamHasGeneratedOutput(data, true) {
				bufferForRetry = false
				for _, frame := range pending {
					if err := helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: frame.kind}, frame.data); err != nil {
						sr.Stop(err)
						return
					}
				}
				pending = nil
			}
			if completed {
				emptyCompletion = !info.Generation.HasOutput
				sr.Done()
			}
			return
		}
		if err := helper.ResponseChunkData(c, *streamResponse, data); err != nil {
			sr.Stop(err)
			return
		}
		if completed {
			sr.Done()
		}
	})
	if streamErr != nil {
		return nil, streamErr
	}
	finish := func() *types.NewAPIError {
		for _, frame := range pending {
			if err := helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: frame.kind}, frame.data); err != nil {
				info.StreamStatus.RecordError(err.Error())
				break
			}
		}
		return nil
	}
	common.SetContextKey(c, constant.ContextKeyResponseStreamStatus, info.StreamStatus)
	observeResponsesStreamEnd(c, info.StreamStatus)
	usage := accumulator.Finish()
	if bufferForRetry && emptyCompletion && !c.Writer.Written() && !info.StreamStatus.HasErrors() && c.Request.Context().Err() == nil {
		info.CompleteEmptyResponse = finish
		return usage, newEmptyResponseError()
	}
	finish()
	return usage, nil
}

func rewriteSGLangResponsesCreatedAt(info *relaycommon.RelayInfo, payload []byte, path string, createdAt dto.IntValue) []byte {
	if info.GetChannelType() != constant.ChannelTypeSGLang {
		return payload
	}
	if !ojson.GetBytes(payload, path).Exists() {
		return payload
	}
	patched, err := ojson.SetBytes(payload, path, int(createdAt))
	if err != nil {
		return payload
	}
	return patched
}
