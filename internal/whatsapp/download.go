package whatsapp

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"go.mau.fi/whatsmeow"
)

type downloadCommand struct {
	ctx     context.Context
	message whatsmeow.DownloadableMessage
	file    whatsmeow.File
	result  chan error
}

var errMediaLimit = errors.New("media_size_limit")

type memoryMedia struct {
	data []byte
	pos  int64
}

func (m *memoryMedia) Read(p []byte) (int, error) {
	n, err := m.ReadAt(p, m.pos)
	m.pos += int64(n)
	return n, err
}
func (m *memoryMedia) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errMediaLimit
	}
	if off >= int64(len(m.data)) {
		return 0, io.EOF
	}
	n := copy(p, m.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
func (m *memoryMedia) Write(p []byte) (int, error) {
	n, err := m.WriteAt(p, m.pos)
	m.pos += int64(n)
	return n, err
}
func (m *memoryMedia) WriteAt(p []byte, off int64) (int, error) {
	const limit = 32<<20 + 64
	if off < 0 || off > limit || int64(len(p)) > limit-off {
		return 0, errMediaLimit
	}
	end := int(off) + len(p)
	if end > len(m.data) {
		m.data = append(m.data, make([]byte, end-len(m.data))...)
	}
	return copy(m.data[int(off):], p), nil
}
func (m *memoryMedia) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
	case io.SeekCurrent:
		off += m.pos
	case io.SeekEnd:
		off += int64(len(m.data))
	default:
		return 0, errMediaLimit
	}
	if off < 0 || off > (32<<20+64) {
		return 0, errMediaLimit
	}
	m.pos = off
	return off, nil
}
func (m *memoryMedia) Truncate(size int64) error {
	if size < 0 || size > (32<<20+64) {
		return errMediaLimit
	}
	if size <= int64(len(m.data)) {
		m.data = m.data[:size]
	} else {
		m.data = append(m.data, make([]byte, int(size)-len(m.data))...)
	}
	return nil
}

type mediaInfo int64

func (i mediaInfo) Name() string                  { return "media" }
func (i mediaInfo) Size() int64                   { return int64(i) }
func (i mediaInfo) Mode() os.FileMode             { return 0600 }
func (i mediaInfo) ModTime() time.Time            { return time.Time{} }
func (i mediaInfo) IsDir() bool                   { return false }
func (i mediaInfo) Sys() any                      { return nil }
func (m *memoryMedia) Stat() (os.FileInfo, error) { return mediaInfo(len(m.data)), nil }

// DownloadBytes keeps decrypted media in bounded memory.
func (s *Sessions) DownloadBytes(ctx context.Context, scope SessionScope, msg whatsmeow.DownloadableMessage) ([]byte, error) {
	value, ok := s.controls.Load(scope)
	if !ok {
		return nil, ErrSessionUnavailable
	}
	w := value.(*sessionWorker)
	file := &memoryMedia{}
	cmd := downloadCommand{ctx: ctx, message: msg, file: file, result: make(chan error, 1)}
	select {
	case w.downloads <- cmd:
	case <-w.done:
		return nil, ErrSessionUnavailable
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := <-cmd.result; err != nil {
		return nil, err
	}
	if int64(len(file.data)) > 32<<20 {
		return nil, errMediaLimit
	}
	return file.data, nil
}
