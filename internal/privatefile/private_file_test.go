package privatefile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCreateMakesNewFileOnlyForCurrentUser(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")

	file, err := Create(path)
	if err != nil {
		t.Fatalf("Expected file created, got: %v", err)
	}
	if _, err := file.Write([]byte("data")); err != nil {
		t.Fatalf("Expected write, got: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Expected close, got: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil || string(data) != "data" {
		t.Fatalf("Expected written data, got: %q, %v", data, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Expected file info, got: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("Expected mode 0600, got: %v", info.Mode().Perm())
		}
	}
}

func TestCreateNeverOverwritesExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatalf("Expected file written, got: %v", err)
	}

	if _, err := Create(path); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("Expected file exists error, got: %v", err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "old" {
		t.Fatalf("Expected old content kept, got: %q", data)
	}
}
