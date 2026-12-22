package secretfile

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestAT28_SecretReadsRejectPipesAndOversizeWithoutTruncation(t *testing.T) {
	d := t.TempDir()
	file := filepath.Join(d, "credential")
	pipe := filepath.Join(d, "pipe")
	if err := syscall.Mkfifo(pipe, 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := Read(pipe, 4, 0); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("accepted FIFO")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked opening FIFO")
	}
	if err := os.WriteFile(file, []byte("1234"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "current")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	data, err := Read(link, 4, 0077)
	if err != nil || string(data) != "1234" {
		t.Fatalf("valid rotated file: %v", err)
	}
	if err := os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(link, 4, 0077); err == nil {
		t.Fatal("public token")
	}
	if _, err := Read(link, 4, 0); err != nil {
		t.Fatalf("unexpected permissions policy: %v", err)
	}
	if err := os.WriteFile(file, []byte("12345"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{d, file, link, filepath.Join(d, "missing")} {
		if data, err := Read(p, 4, 0); err == nil || data != nil {
			t.Fatal("expected read rejection without partial data")
		}
	}
}
