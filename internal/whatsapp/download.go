package whatsapp

import (
	"context"
	"errors"
	"io"
	"os"

	"go.mau.fi/whatsmeow"
)

type downloadCommand struct {
	ctx     context.Context
	message whatsmeow.DownloadableMessage
	file    *os.File
	result  chan error
}

var errMediaLimit = errors.New("media_size_limit")

// Do not embed os.File. Its ReaderFrom method would bypass the size limit.
type limitedFile struct {
	file  *os.File
	limit int64
}

func (f *limitedFile) Read(p []byte) (int, error)                { return f.file.Read(p) }
func (f *limitedFile) ReadAt(p []byte, off int64) (int, error)   { return f.file.ReadAt(p, off) }
func (f *limitedFile) Seek(off int64, whence int) (int64, error) { return f.file.Seek(off, whence) }
func (f *limitedFile) Stat() (os.FileInfo, error)                { return f.file.Stat() }
func (f *limitedFile) Truncate(size int64) error {
	if size < 0 || size > f.limit {
		return errMediaLimit
	}
	return f.file.Truncate(size)
}
func (f *limitedFile) WriteAt(p []byte, off int64) (int, error) {
	if off < 0 || off > f.limit || int64(len(p)) > f.limit-off {
		return 0, errMediaLimit
	}
	return f.file.WriteAt(p, off)
}
func (f *limitedFile) Write(p []byte) (int, error) {
	off, err := f.file.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	if off < 0 || off > f.limit || int64(len(p)) > f.limit-off {
		return 0, errMediaLimit
	}
	return f.file.Write(p)
}

// Download writes into a caller-owned temporary file with a strict size limit.
func (s *Sessions) Download(ctx context.Context, scope SessionScope, msg whatsmeow.DownloadableMessage, file *os.File) error {
	value, ok := s.controls.Load(scope)
	if !ok {
		return ErrSessionUnavailable
	}
	w := value.(*sessionWorker)
	cmd := downloadCommand{ctx: ctx, message: msg, file: file, result: make(chan error, 1)}
	select {
	case w.downloads <- cmd:
	case <-w.done:
		return ErrSessionUnavailable
	case <-ctx.Done():
		return ctx.Err()
	}
	// The file must remain open until the download goroutine has stopped.
	return <-cmd.result
}
