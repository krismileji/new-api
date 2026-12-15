package service

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
)

type ChannelContextCheckReport struct {
	Config       ChannelContextCheckConfig `json:"config"`
	Rows         []contextCheckRow         `json:"rows"`
	Recent       []contextCheckSample      `json:"recent"`
	Dropped      uint64                    `json:"instance_dropped"`
	SummarySince int64                     `json:"summary_since"`
}

type contextCheckRow struct {
	ChannelID            int    `json:"channel_id"`
	Model                string `json:"model"`
	Protocol             string `json:"protocol"`
	Checked              int    `json:"checked"`
	AttributionChecks    int    `json:"attribution_checks"`
	EstimateChecks       int    `json:"estimate_checks"`
	Inconclusive         int    `json:"inconclusive"`
	AttributionAnomalies int    `json:"attribution_anomalies"`
	EstimateAnomalies    int    `json:"estimate_anomalies"`
	RepeatedAttribution  bool   `json:"repeated_attribution"`
	RepeatedEstimate     bool   `json:"repeated_estimate"`
	MaxDifference        int    `json:"max_difference"`

	OutputEstimateChecks    int  `json:"output_estimate_checks"`
	OutputInconclusive      int  `json:"output_inconclusive"`
	OutputEstimateAnomalies int  `json:"output_estimate_anomalies"`
	RepeatedOutputEstimate  bool `json:"repeated_output_estimate"`
	MaxOutputDifference     int  `json:"max_output_difference"`
}

type ChannelContextCheckFilter struct {
	ChannelID int
	Model     string
	Protocol  string
	Result    string
}

func (sample *contextCheckSample) matchesResult(result string) bool {
	outputAnomaly := sample.Output != nil && sample.Output.Anomaly
	switch result {
	case "all":
		return true
	case "attribution", "estimate":
		return sample.Anomaly && sample.Method == result
	case "output":
		return outputAnomaly
	case "inconclusive":
		return sample.Method == "" || (sample.Output != nil && sample.Output.Reference == nil)
	default:
		return sample.Anomaly || outputAnomaly
	}
}

func GetChannelContextCheckReport(ctx context.Context, filter ChannelContextCheckFilter) (ChannelContextCheckReport, error) {
	config, err := GetChannelContextCheckConfig(ctx)
	report := ChannelContextCheckReport{Config: config.ChannelContextCheckConfig, Rows: []contextCheckRow{}, Recent: []contextCheckSample{}, Dropped: contextChecks.dropped.Load()}
	if err != nil {
		return report, err
	}
	now := time.Now()
	since := now.Add(-24 * time.Hour).Unix()
	report.SummarySince = since
	minScore := now.Add(-time.Duration(config.RetentionDays) * 24 * time.Hour).Unix()
	client := common.RedisMonitorReadClient()
	grouped := make(map[[3]string]*contextCheckRow)
	rows, err := client.ZRevRangeByScore(ctx, contextCheckSamplesKey, &redis.ZRangeBy{
		Min: strconv.FormatInt(minScore, 10), Max: "+inf", Count: contextCheckRetentionLimit,
	}).Result()
	if err != nil {
		return report, err
	}
	for _, raw := range rows {
		var sample contextCheckSample
		if common.UnmarshalJsonStr(raw, &sample) != nil {
			continue
		}
		if filter.ChannelID != 0 && (sample.ChannelID != filter.ChannelID || sample.Model != filter.Model || sample.Protocol != filter.Protocol) {
			continue
		}
		if len(report.Recent) < 100 && sample.matchesResult(filter.Result) {
			report.Recent = append(report.Recent, sample)
		}
		if len(report.Recent) == 100 && (filter.ChannelID != 0 || sample.At < since) {
			break
		}
		if filter.ChannelID != 0 || sample.At < since {
			continue
		}
		key := [3]string{strconv.Itoa(sample.ChannelID), sample.Model, sample.Protocol}
		row := grouped[key]
		if row == nil {
			row = &contextCheckRow{ChannelID: sample.ChannelID, Model: sample.Model, Protocol: sample.Protocol}
			grouped[key] = row
		}
		row.Checked++
		switch sample.Method {
		case "attribution":
			row.AttributionChecks++
			if sample.Anomaly {
				row.AttributionAnomalies++
			}
		case "estimate":
			row.EstimateChecks++
			if sample.Anomaly {
				row.EstimateAnomalies++
			}
		default:
			row.Inconclusive++
		}
		row.MaxDifference = max(row.MaxDifference, sample.Difference)
		if sample.Output != nil {
			if sample.Output.Reference != nil {
				row.OutputEstimateChecks++
				if sample.Output.Anomaly {
					row.OutputEstimateAnomalies++
				}
			} else {
				row.OutputInconclusive++
			}
			row.MaxOutputDifference = max(row.MaxOutputDifference, sample.Output.Difference)
		}
	}
	for _, row := range grouped {
		row.RepeatedAttribution = row.AttributionAnomalies >= config.AnomalyCount
		row.RepeatedEstimate = row.EstimateAnomalies >= config.AnomalyCount
		row.RepeatedOutputEstimate = row.OutputEstimateAnomalies >= config.AnomalyCount
		report.Rows = append(report.Rows, *row)
	}
	slices.SortFunc(report.Rows, func(a, b contextCheckRow) int {
		if a.RepeatedAttribution != b.RepeatedAttribution {
			if a.RepeatedAttribution {
				return -1
			}
			return 1
		}
		aRepeated := a.RepeatedEstimate || a.RepeatedOutputEstimate
		bRepeated := b.RepeatedEstimate || b.RepeatedOutputEstimate
		if aRepeated != bRepeated {
			if aRepeated {
				return -1
			}
			return 1
		}
		if order := cmp.Compare(max(b.MaxDifference, b.MaxOutputDifference), max(a.MaxDifference, a.MaxOutputDifference)); order != 0 {
			return order
		}
		if a.ChannelID != b.ChannelID {
			if a.ChannelID < b.ChannelID {
				return -1
			}
			return 1
		}
		if order := cmp.Compare(a.Model, b.Model); order != 0 {
			return order
		}
		return cmp.Compare(a.Protocol, b.Protocol)
	})
	return report, nil
}
