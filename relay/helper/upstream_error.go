package helper

import (
	"bytes"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func publicStreamData(c *gin.Context, data string) string {
	// Avoid resolving channel and proxy addresses for ordinary token deltas.
	if !strings.Contains(data, `"error"`) && !strings.Contains(data, `"response.failed"`) {
		return data
	}
	return string(MaskUpstreamErrorEvent(common.StringToByteSlice(data), common.UpstreamAddresses(c)))
}

// MaskUpstreamErrorEvent handles provider events forwarded directly to the
// client. Only replace error strings, preserving output, tool arguments,
// numeric IDs and the original event used by monitoring and settlement.
func MaskUpstreamErrorEvent(data []byte, upstreamURLs []string) []byte {
	if len(upstreamURLs) == 0 || (!bytes.Contains(data, []byte(`"error"`)) && !bytes.Contains(data, []byte(`"response.failed"`))) {
		return data
	}
	if !kitutil.Valid(data) {
		return data
	}
	root := gjson.ParseBytes(data)
	eventType := root.Get("type").Str
	failed := eventType == "error" || eventType == "response.failed"
	var out []byte
	last := 0
	var visit func(gjson.Result, bool)
	visit = func(value gjson.Result, diagnostic bool) {
		switch value.Type {
		case gjson.JSON:
			value.ForEach(func(key, child gjson.Result) bool {
				switch {
				case diagnostic || key.Str == "error":
					visit(child, true)
				case key.Str == "response" || key.Str == "status_details":
					visit(child, false)
				case failed && (key.Str == "message" || key.Str == "detail" || key.Str == "metadata"):
					visit(child, true)
				}
				return true
			})
		case gjson.String:
			if !diagnostic {
				return
			}
			masked := common.MaskSensitiveInfo(value.Str, upstreamURLs...)
			if masked == value.Str {
				return
			}
			encoded, err := common.Marshal(masked)
			if err != nil {
				encoded = []byte(`"***"`)
			}
			out = append(out, data[last:value.Index]...)
			out = append(out, encoded...)
			last = value.Index + len(value.Raw)
		}
	}
	visit(root, false)
	if last == 0 {
		return data
	}
	return append(out, data[last:]...)
}
