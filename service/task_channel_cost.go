package service

import (
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

// PrepareTaskChannelCost runs before inserting a submitted task so polling can
// recover the cost event and frozen conversion without the HTTP request context.
func PrepareTaskChannelCost(ctx *gin.Context, task *model.Task) {
	if task == nil || task.PrivateData.BillingContext == nil {
		return
	}
	bc := task.PrivateData.BillingContext
	if bc.ChannelCostEventId != "" {
		return
	}
	bc.ChannelCostEventId = "task:" + task.TaskID
	if bc.TieredSnapshot != nil {
		snapshot := channelDailyCostSnapshotFromContext(ctx, task.ChannelId)
		if snapshot.Configured {
			bc.ChannelCostSnapshot = &model.TaskChannelCostSnapshot{CostRatioCNY: snapshot.CostRatioCNY}
		}
	}
}

// RecordTaskChannelTestDailyCost accounts for the upstream image without
// creating a durable task, charging a wallet or crediting channel income.
func RecordTaskChannelTestDailyCost(ctx *gin.Context, info *relaycommon.RelayInfo) {
	if info.TieredBillingSnapshot == nil {
		RecordPerCallChannelDailyCost(ctx, info.ChannelId, info.OriginModelName, info.PriceData)
		return
	}
	snapshot := channelDailyCostSnapshotWithRelayInfo(channelDailyCostSnapshotFromContext(ctx, info.ChannelId), info)
	if !snapshot.Configured {
		recordChannelDailyCostEvent(ctx, snapshot, 0, 0, 1)
		return
	}
	cost := model.TaskChannelCostSnapshot{CostRatioCNY: snapshot.CostRatioCNY}
	amount, err := cost.ExpressionCost(info.TieredBillingSnapshot)
	if err != nil {
		recordChannelDailyCostEvent(ctx, snapshot, 0, 0, 1)
		return
	}
	recordChannelDailyCostEvent(ctx, snapshot, amount, 1, 0)
}
