package service

import (
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// Match credential names, not fields such as max_tokens and token_count.
const tokenProtectionCredential = `(?:(?:x[-_ ]?)?api[-_ ]?keys?|(?:(?:access|refresh|session|auth|id|security|api)[-_ ]?)?token|` +
	`authorization|auth|cookies?|session[-_ ]?id|password|passwd|pwd|passphrase|credentials?|signature|jwt|` +
	`(?:(?:client|api)[-_ ]?)?secret|(?:private|secret|(?:secret[-_ ]?)?access|signing)[-_ ]?key)`

var (
	tokenProtectionField      = regexp.MustCompile(`(?i)^(?:key|(?:[a-z0-9]+[-_. ])*(?:` + tokenProtectionCredential + `|headers?|session|bearer))$`)
	tokenProtectionHeader     = regexp.MustCompile(`(?i)(\b(?:authorization|cookie)[ \t]*:[ \t]*)[^\r\n]+`)
	tokenProtectionPrivateKey = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`)
	// Quoted values can contain whitespace and escaped quotes, including
	// incomplete values when only a prefix of an error was available.
	tokenProtectionAssignment = regexp.MustCompile(`(?i)((?:\b|_)` + tokenProtectionCredential + `["']?\s*[:=：]\s*)` +
		`(?:(")(?:\\.|[^"\\])*(?:"|\\?$)|(')(?:\\.|[^'\\])*(?:'|\\?$)|(?:(?:basic|bearer)\s+)?[^\s,"'}\]]+)`)
	tokenProtectionLiteral = regexp.MustCompile(`(?i)\b(?:(?:sk-|nap_)[a-z0-9_.-]+|bearer[ \t]+[a-z0-9._~+/=-]+|AIza[a-z0-9_-]{30,}|eyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]+)`)
)

// MaskTokenProtectionText sanitizes extracted dialogue, errors and review notes.
func MaskTokenProtectionText(text string) string {
	if strings.Contains(text, "-----BEGIN ") {
		text = tokenProtectionPrivateKey.ReplaceAllString(text, "***")
	}
	if strings.ContainsAny(text, ":.") {
		text = common.MaskSensitiveInfo(text)
	}
	if strings.ContainsAny(text, ":=：") {
		text = tokenProtectionHeader.ReplaceAllString(text, "${1}***")
		text = tokenProtectionAssignment.ReplaceAllString(text, "${1}${2}${3}***${2}${3}")
	}
	return tokenProtectionLiteral.ReplaceAllString(text, "***")
}

// MaskTokenProtectionJSON never falls back to storing malformed or partial JSON.
func MaskTokenProtectionJSON(data []byte) string {
	var value any
	if common.UnmarshalNoCopy(data, &value) != nil {
		return ""
	}
	body, err := common.Marshal(maskTokenProtectionValue(value))
	if err != nil {
		return ""
	}
	return string(body)
}

func maskTokenProtectionValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if tokenProtectionField.MatchString(strings.TrimSpace(key)) {
				v[key] = "***"
				continue
			}
			v[key] = maskTokenProtectionValue(item)
		}
	case []any:
		for i, item := range v {
			v[i] = maskTokenProtectionValue(item)
		}
	case string:
		return MaskTokenProtectionText(v)
	}
	return value
}
