package operation_setting

import (
	"reflect"

	"github.com/QuantumNous/new-api/common"
)

type ChannelAffinityRules []ChannelAffinityRule

// Compare the complete former templates, including extension fields, before
// changing a stored rule. A matching name alone does not identify a default.
var legacyAffinityTemplates = make(map[string]map[string]any)

func init() {
	for _, rule := range channelAffinitySetting.Rules {
		rule.SessionMode = ""
		rule.IncludeModelName = false
		rule.SkipRetryOnFailure = true
		data, err := common.Marshal(rule)
		if err != nil {
			panic(err)
		}
		var template map[string]any
		if err := common.Unmarshal(data, &template); err != nil {
			panic(err)
		}
		legacyAffinityTemplates[rule.Name] = template
	}
}

func (rules *ChannelAffinityRules) UnmarshalJSON(data []byte) error {
	_, err := rules.DecodeConfig(data)
	return err
}

// DecodeConfig gives the settings API and runtime the same rule defaults.
// Decode into fresh entries so omitted settings on a custom rule cannot
// inherit values from a prior configuration at the same index.
func (rules *ChannelAffinityRules) DecodeConfig(data []byte) ([]byte, error) {
	var decoded []ChannelAffinityRule
	if err := common.Unmarshal(data, &decoded); err != nil {
		return nil, err
	}
	var entries []common.RawMessage
	changed := false
	for i := range decoded {
		rule := &decoded[i]
		original, builtIn := legacyAffinityTemplates[rule.Name]
		if !builtIn || rule.SessionMode != "" || !rule.SkipRetryOnFailure || rule.IncludeModelName {
			continue
		}
		if entries == nil {
			if err := common.Unmarshal(data, &entries); err != nil {
				return nil, err
			}
		}
		var fields map[string]any
		if err := common.Unmarshal(entries[i], &fields); err != nil {
			return nil, err
		}
		// Saving an unchanged template in the former visual editor added
		// these empty fields. Ignore them only in the comparison copy.
		if agents, ok := fields["user_agent_include"].([]any); ok && len(agents) == 0 {
			delete(fields, "user_agent_include")
		}
		sources, _ := fields["key_sources"].([]any)
		for _, source := range sources {
			if entry, ok := source.(map[string]any); ok && entry["type"] == "gjson" && entry["key"] == "" {
				delete(entry, "key")
			}
		}
		if !reflect.DeepEqual(fields, original) {
			continue
		}
		rule.UserAgentInclude = nil
		rule.SessionMode = "inherit"
		rule.IncludeModelName = true
		rule.SkipRetryOnFailure = false
		encoded, err := common.Marshal(rule)
		if err != nil {
			return nil, err
		}
		entries[i] = encoded
		changed = true
	}
	*rules = decoded
	if changed {
		return common.Marshal(entries)
	}
	return data, nil
}
