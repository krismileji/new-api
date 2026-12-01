package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

func buildProbeRequest(model, path string) ([]byte, error) {
	if path != "" {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, maxBodyBytes+1))
		var request map[string]common.RawMessage
		if err != nil || len(data) > maxBodyBytes || common.Unmarshal(data, &request) != nil || request == nil {
			return nil, errors.New("请求文件必须是有效的 Responses JSON 对象，大小不超过 8 MiB")
		}
		if len(request["input"]) == 0 {
			return nil, errors.New("请求文件缺少 input")
		}
		for _, key := range []string{"conversation", "previous_response_id"} {
			if value := strings.TrimSpace(string(request[key])); value != "" && value != "null" {
				return nil, fmt.Errorf("跨渠道测试需要独立请求，请移除 %s", key)
			}
		}
		request["model"], err = common.Marshal(model)
		if err != nil {
			return nil, err
		}
		return common.Marshal(request)
	}

	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	regions := [...]string{"harbor", "foothills", "valley", "ridge", "lakeside", "orchard", "plateau"}
	assets := [...]string{"pump station", "pressure valve", "backup generator", "flow meter", "intake filter", "storage tank", "control panel", "heat exchanger", "transfer pipe"}
	actions := [...]string{"recorded baseline pressure", "replaced a worn fitting", "checked the control relay", "verified the alarm threshold", "updated the service label", "inspected the backup supply", "measured the return flow", "secured the access panel"}
	// This is the 219,991-token sample measured with o200k_base, before message framing.
	const recordCount = 7795
	const recordsPerMessage = 100
	input := make([]message, 0, 157)
	for start := 1; start <= recordCount; start += recordsPerMessage {
		var content strings.Builder
		for recordID := start; recordID < min(start+recordsPerMessage, recordCount+1); recordID++ {
			fmt.Fprintf(&content, "Record %06d: The %s crew serviced the %s, %s, and scheduled a follow-up in %d days.\n",
				recordID, regions[recordID%len(regions)], assets[(recordID/3)%len(assets)], actions[(recordID/11)%len(actions)], 2+(recordID*17)%47)
		}
		input = append(input,
			message{Role: "user", Content: content.String()},
			message{Role: "assistant", Content: "Received the synthetic maintenance records."},
		)
	}
	input = append(input, message{Role: "user", Content: "This is a synthetic context-length test. Reply with exactly OK."})
	return common.Marshal(map[string]any{"model": model, "input": input, "stream": true, "max_output_tokens": 128})
}
