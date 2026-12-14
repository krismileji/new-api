package service

import (
	"errors"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/types"
)

type alphaSearchUnsupportedError struct{ error }

func (err alphaSearchUnsupportedError) Unwrap() error { return err.error }

func isAlphaSearchUnsupported(err *types.NewAPIError) bool {
	var unsupported alphaSearchUnsupportedError
	return errors.As(err, &unsupported)
}

// ClassifyAlphaSearchError marks missing endpoint errors before status mapping.
// The marker preserves the original message, status, and retry policy.
func ClassifyAlphaSearchError(err *types.NewAPIError, upstream bool) *types.NewAPIError {
	message := strings.ToLower(strings.TrimSpace(err.Error()))
	unsupported := message == "channel does not support /v1/alpha/search" ||
		strings.HasPrefix(message, "advanced custom channel does not support request path /v1/alpha/search for model ") ||
		strings.HasPrefix(message, "plugin ") && strings.Contains(message, " has no relay route for /v1/alpha/search and model ")
	if upstream {
		switch message {
		case "unsupported endpoint", "endpoint not supported", "endpoint not found", "route not found", "invalid url (post /v1/alpha/search)":
			unsupported = true
		}
		switch err.StatusCode {
		case http.StatusMethodNotAllowed, http.StatusNotImplemented:
			unsupported = true
		case http.StatusNotFound:
			switch err.GetErrorCode() {
			case types.ErrorCodeBadResponseStatusCode, "unknown_error", "not_found":
				unsupported = unsupported || message == "" || message == "not found" ||
					message == "404 page not found" || message == "bad response status code 404"
			}
		}
		switch err.GetErrorCode() {
		case "unsupported_endpoint", "endpoint_not_found", "route_not_found", "unsupported_route":
			unsupported = true
		}
	}
	if unsupported {
		cause := err.Err
		if cause == nil {
			cause = errors.New(err.Error())
		}
		err.Err = alphaSearchUnsupportedError{cause}
	}
	return err
}
