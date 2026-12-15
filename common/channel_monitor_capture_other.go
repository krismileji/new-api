//go:build !windows

package common

import "io"

// NewContentCaptureReader returns a cursor that survives relay cleanup.
func NewContentCaptureReader(storage BodyStorage) (io.ReadCloser, error) {
	return storage.NewReader()
}
