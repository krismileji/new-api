package service

import (
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
)

func TaskErrorFromBillingAPIError(apiErr *types.NewAPIError) *taskdto.TaskError {
	taskErr := TaskErrorFromAPIError(apiErr)
	if taskErr != nil {
		// A failed reservation precedes dispatch, even when it wraps a channel error.
		taskErr.LocalError = true
	}
	return taskErr
}
