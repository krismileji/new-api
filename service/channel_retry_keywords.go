package service

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
)

const (
	RetryIncludeKeywordsOptionKey = "ChannelMonitorRetryIncludeKeywords"
	RetryIncludeKeywordsReason    = "命中重试关键字"
)

func ValidateRetryIncludeKeywords(raw string) error {
	count := 0
	for line := range strings.SplitSeq(raw, "\n") {
		keyword := strings.TrimSpace(line)
		if keyword == "" {
			continue
		}
		count++
		if count > 32 {
			return errors.New("重试关键字最多支持 32 个")
		}
		if utf8.RuneCountInString(keyword) > 128 {
			return errors.New("重试关键字长度不能超过 128 个字符")
		}
	}
	return nil
}

// ShouldIncludeErrorInRetry matches the original error before display mappings.
// Callers must still enforce retry budgets, exclusions and response boundaries.
func ShouldIncludeErrorInRetry(raw string) bool {
	if raw == "" {
		return false
	}
	common.OptionMapRWMutex.RLock()
	keywords := common.OptionMap[RetryIncludeKeywordsOptionKey]
	common.OptionMapRWMutex.RUnlock()
	if ValidateRetryIncludeKeywords(keywords) != nil {
		return false
	}
	message := strings.ToLower(raw)
	for line := range strings.SplitSeq(keywords, "\n") {
		keyword := strings.TrimSpace(line)
		if keyword != "" && strings.Contains(message, strings.ToLower(keyword)) {
			return true
		}
	}
	return false
}
