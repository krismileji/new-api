package openai

import (
	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type responsesStreamFrame struct {
	kind string
	data string
}

// Inspect the upstream status before a conversion can discard it. Some
// compatible providers omit status on otherwise complete JSON responses.
func observeResponsesJSONStatus(c *gin.Context, raw []byte) {
	if len(raw) == 0 {
		return
	}
	var status string
	service.RequestPolicy(c).ResponseIncomplete = common.Unmarshal(raw, &status) != nil || status != "completed"
}

// Chat accepts [DONE] alone. Responses needs a protocol terminal even when
// the transport ended cleanly or the converter emitted a final Chat chunk.
func observeResponsesStreamEnd(c *gin.Context, stream *relaycommon.StreamStatus) {
	stream.RequireTerminal()
	outcome := stream.OutcomeSnapshot()
	if outcome.EndReason == relaycommon.StreamEndReasonDone && outcome.Response == relaycommon.ResponseOutcomeUnknown {
		service.RequestPolicy(c).ResponseIncomplete = true
	}
}
