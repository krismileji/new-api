package controller

import (
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

func processChannelError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError, info *relaycommon.RelayInfo) {
	processChannelErrorWithTiming(c, channelError, err, false, false, nil, false, info)
}

// Callers outside the relay retry loops have no pending in-place retry.
func processChannelErrorWithTiming(
	c *gin.Context,
	channelError types.ChannelError,
	err *types.NewAPIError,
	willRetry, monitorRetryAttempt bool,
	attemptDuration *time.Duration,
	finalRetrySummary bool,
	relayInfos ...*relaycommon.RelayInfo,
) {
	decision := relayRetryNone
	if willRetry {
		decision = relayRetryOrdinary
	}
	processRelayAttemptError(c, channelError, err, decision, monitorRetryAttempt, attemptDuration, finalRetrySummary, relayInfos...)
}
