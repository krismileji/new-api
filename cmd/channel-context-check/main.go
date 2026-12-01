package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const maxBodyBytes = 8 << 20

type tokenCount struct {
	InputTokens int64 `json:"input_tokens"`
}

type responsesResult struct {
	ID     string `json:"id"`
	Model  string `json:"model"`
	Status string `json:"status"`
	Usage  struct {
		InputTokens        int64 `json:"input_tokens"`
		InputTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
		Attribution *struct {
			Items         map[string]tokenCount `json:"items"`
			RequestFields map[string]tokenCount `json:"request_fields"`
		} `json:"attribution"`
	} `json:"usage"`
	BillingUsage *tokenCount `json:"billing_usage"`
}

type channelResult struct {
	ChannelID               int      `json:"channel_id"`
	Status                  string   `json:"status"`
	RequestID               string   `json:"request_id,omitempty"`
	ResponseID              string   `json:"response_id,omitempty"`
	Model                   string   `json:"model,omitempty"`
	InputTokens             int64    `json:"input_tokens,omitempty"`
	CachedTokens            *int64   `json:"cached_tokens,omitempty"`
	BillingInputTokens      *int64   `json:"billing_input_tokens,omitempty"`
	UnattributedInputTokens *int64   `json:"unattributed_input_tokens,omitempty"`
	ExtraInputTokens        *int64   `json:"extra_input_tokens,omitempty"`
	ExtraPercent            *float64 `json:"extra_percent,omitempty"`
	Error                   string   `json:"error,omitempty"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	gateway := flag.String("gateway", "", "网关地址，例如 https://gateway.example.com")
	model := flag.String("model", "", "各渠道都支持的 Responses 模型名")
	reference := flag.Int("reference", 0, "已知正常的参考渠道 ID")
	channels := flag.String("channels", "", "待测渠道 ID，用逗号分隔")
	requestPath := flag.String("request", "", "可选的 Responses 请求 JSON 文件，默认发送约 22 万 token 的合成对话")
	minExtra := flag.Int64("min-extra", 10000, "标记异常所需的最小额外输入 token")
	minPercent := flag.Int("min-percent", 10, "标记异常所需的最小额外输入百分比，须与最小 token 差额同时满足")
	flag.Parse()
	endpoint, err := url.Parse(strings.TrimSpace(*gateway))
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return errors.New("请通过 -gateway 指定有效的网关地址")
	}
	if strings.TrimSpace(*model) == "" || *reference <= 0 || *minExtra <= 0 || *minPercent <= 0 {
		return errors.New("请填写 -model 和 -reference，用量阈值须为正数")
	}
	seen := map[int]bool{*reference: true}
	var ids []int
	for value := range strings.SplitSeq(*channels, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || id <= 0 {
			return errors.New("-channels 须包含有效的渠道 ID")
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) == 0 {
		return errors.New("请至少指定一个待测渠道")
	}
	token := strings.TrimSpace(os.Getenv("CHANNEL_CONTEXT_TEST_TOKEN"))
	if token == "" {
		return errors.New("请在 CHANNEL_CONTEXT_TEST_TOKEN 中设置管理员 API 令牌")
	}
	body, err := buildProbeRequest(strings.TrimSpace(*model), *requestPath)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	endpoint = endpoint.JoinPath("v1/responses")
	baseline := probeChannel(ctx, client, endpoint.String(), token, *reference, body)
	if baseline.Error == "" {
		baseline.Status = "参考渠道"
	}
	if err := printResult(baseline); err != nil {
		return err
	}
	if baseline.Error != "" {
		return errors.New("参考渠道检测失败，无法比较输入用量")
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		result := probeChannel(ctx, client, endpoint.String(), token, id, body)
		result.compare(baseline, *minExtra, *minPercent)
		if err := printResult(result); err != nil {
			return err
		}
	}
	return nil
}

func printResult(result channelResult) error {
	data, err := common.Marshal(result)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, string(data))
	return err
}

func (r *channelResult) compare(reference channelResult, minExtra int64, minPercent int) {
	if r.Error != "" {
		return
	}
	if r.Model != reference.Model {
		r.Status = "返回模型与参考渠道不同"
		return
	}
	delta := r.InputTokens - reference.InputTokens
	percent := float64(delta) * 100 / float64(reference.InputTokens)
	r.ExtraInputTokens = &delta
	r.ExtraPercent = &percent
	r.Status = "用量差额低于阈值"
	if delta >= minExtra && percent >= float64(minPercent) {
		r.Status = "输入用量异常偏高"
	}
}

func probeChannel(ctx context.Context, client *http.Client, endpoint, token string, id int, body []byte) (result channelResult) {
	result = channelResult{ChannelID: id, Status: "检测失败"}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		result.Error = err.Error()
		return result
	}
	req.Header.Set("Authorization", "Bearer "+token+"-"+strconv.Itoa(id))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer resp.Body.Close()
	result.RequestID = resp.Header.Get(common.RequestIdKey)
	if resp.StatusCode != http.StatusOK {
		result.Error = fmt.Sprintf("网关返回 HTTP %d", resp.StatusCode)
		return result
	}
	if resp.Header.Get("X-New-Api-Response-Source") == "local_response" {
		result.Error = "请求命中网关本地响应"
		return result
	}
	response, err := readResponse(resp)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.ResponseID = response.ID
	result.Model = response.Model
	result.InputTokens = response.Usage.InputTokens
	result.CachedTokens = &response.Usage.InputTokensDetails.CachedTokens
	if response.BillingUsage != nil {
		result.BillingInputTokens = &response.BillingUsage.InputTokens
	}
	result.UnattributedInputTokens = response.unattributedInputTokens()
	return result
}

func readResponse(resp *http.Response) (responsesResult, error) {
	var result responsesResult
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 4096), maxBodyBytes)
		var data strings.Builder
		for scanner.Scan() {
			line := scanner.Text()
			if line != "" {
				if value, ok := strings.CutPrefix(line, "data:"); ok {
					if data.Len()+len(value)+1 > maxBodyBytes {
						return result, errors.New("流式事件超过大小上限")
					}
					data.WriteString(value)
					data.WriteByte('\n')
				}
				continue
			}
			var event struct {
				Type     string            `json:"type"`
				Response common.RawMessage `json:"response"`
			}
			if data.Len() > 0 && common.UnmarshalJsonStr(data.String(), &event) == nil {
				switch event.Type {
				case "response.completed", "response.done":
					if err := common.Unmarshal(event.Response, &result); err != nil {
						return result, errors.New("终止事件无法解析")
					}
					return result, result.validate()
				case "error", "response.failed", "response.incomplete", "response.cancelled", "response.canceled":
					return result, fmt.Errorf("上游请求未完成（%s）", event.Type)
				}
			}
			data.Reset()
		}
		if err := scanner.Err(); err != nil {
			return result, fmt.Errorf("读取流式响应失败：%w", err)
		}
		return result, errors.New("流式响应缺少完成事件")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil || len(data) > maxBodyBytes || common.Unmarshal(data, &result) != nil {
		return result, errors.New("响应 JSON 无法读取或解析")
	}
	return result, result.validate()
}

func (r responsesResult) validate() error {
	if r.Status != "" && r.Status != "completed" {
		return errors.New("上游请求未完成")
	}
	if r.ID == "" || r.Model == "" || r.Usage.InputTokens <= 0 {
		return errors.New("响应缺少有效的模型、响应 ID 或上游输入用量")
	}
	return nil
}

func (r responsesResult) unattributedInputTokens() *int64 {
	a := r.Usage.Attribution
	if a == nil || len(a.Items) == 0 {
		return nil
	}
	remaining := r.Usage.InputTokens
	for _, counts := range []map[string]tokenCount{a.Items, a.RequestFields} {
		for _, count := range counts {
			if count.InputTokens < 0 || count.InputTokens > remaining {
				return nil
			}
			remaining -= count.InputTokens
		}
	}
	return &remaining
}
