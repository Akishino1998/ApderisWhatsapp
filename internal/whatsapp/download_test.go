package whatsapp

import (
	"errors"
	"io"
	"testing"
)

func TestMemoryMediaLimitsAndRandomAccess(t *testing.T) {
	f := &memoryMedia{}
	if _, err := f.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("ab"), 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(f, buf); err != nil || string(buf) != "1ab4" {
		t.Fatal(string(buf), err)
	}
	if _, err := f.WriteAt([]byte("x"), 32<<20+64); !errors.Is(err, errMediaLimit) {
		t.Fatal(err)
	}
	if err := f.Truncate(32<<20 + 65); !errors.Is(err, errMediaLimit) {
		t.Fatal(err)
	}
	if _, err := f.Seek(-1, io.SeekStart); !errors.Is(err, errMediaLimit) {
		t.Fatal(err)
	}
}
