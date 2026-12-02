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
}

type ChannelContextCheckFilter struct {
	ChannelID int
	Model     string
	Protocol  string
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
		if (filter.ChannelID != 0 || sample.Anomaly || sample.Method == "") && len(report.Recent) < 100 {
			report.Recent = append(report.Recent, sample)
		}
		if filter.ChannelID != 0 && len(report.Recent) == 100 {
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
	}
	for _, row := range grouped {
		row.RepeatedAttribution = row.AttributionAnomalies >= config.AnomalyCount
		row.RepeatedEstimate = row.EstimateAnomalies >= config.AnomalyCount
		report.Rows = append(report.Rows, *row)
	}
	slices.SortFunc(report.Rows, func(a, b contextCheckRow) int {
		if a.RepeatedAttribution != b.RepeatedAttribution {
			if a.RepeatedAttribution {
				return -1
			}
			return 1
		}
		if a.RepeatedEstimate != b.RepeatedEstimate {
			if a.RepeatedEstimate {
				return -1
			}
			return 1
		}
		if a.MaxDifference != b.MaxDifference {
			if a.MaxDifference > b.MaxDifference {
				return -1
			}
			return 1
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
