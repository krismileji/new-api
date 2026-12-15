package common

import (
	"io"
	"os"
	"sync/atomic"

	"golang.org/x/sys/windows"
)

// NewContentCaptureReader lets the relay remove a disk cache file before the
// background consumer finishes reading it. os.Open omits FILE_SHARE_DELETE.
func NewContentCaptureReader(storage BodyStorage) (io.ReadCloser, error) {
	d, ok := storage.(*diskStorage)
	if !ok {
		return storage.NewReader()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if atomic.LoadInt32(&d.closed) != 0 {
		return nil, ErrStorageClosed
	}
	path, err := windows.UTF16PtrFromString(d.filePath)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(path, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(handle), d.filePath), nil
}
