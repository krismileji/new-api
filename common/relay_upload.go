package common

import "io"

// ReleaseUploadedBody retires a private outbound memory body after DoRequest
// returns and transport retries are over. A pass-through body borrows inbound
// storage and has no matching owner. Disk storage retains its normal cleanup.
func ReleaseUploadedBody(body io.Reader, owner io.Closer) {
	storage, ok := owner.(*memoryStorage)
	if !ok {
		return
	}
	reader, ok := body.(*replayableBodyReader)
	if !ok || reader.storage != storage {
		return
	}
	reader.mu.Lock()
	defer reader.mu.Unlock()
	if reader.closed || reader.ended {
		_ = storage.Close()
		return
	}
	// The upstream can return headers before net/http starts or finishes
	// reading the upload. Wait for its Close without blocking the response.
	reader.releaseOnClose = true
}
