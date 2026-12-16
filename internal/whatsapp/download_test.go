package whatsapp

import (
	"errors"
	"os"
	"testing"
)

func TestLimitedFile(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "media")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	f := &limitedFile{file: file, limit: 4}
	if _, err = f.Write([]byte("1234")); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write([]byte("5")); !errors.Is(err, errMediaLimit) {
		t.Fatal(err)
	}
	if _, err = f.WriteAt([]byte("x"), 4); !errors.Is(err, errMediaLimit) {
		t.Fatal(err)
	}
	if err = f.Truncate(5); !errors.Is(err, errMediaLimit) {
		t.Fatal(err)
	}
}
