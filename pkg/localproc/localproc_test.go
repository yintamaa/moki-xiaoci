package localproc

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestPublishAddressReplacesCompleteRecord(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "control")
	if err := PublishAddress(record, "old"); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := PublishAddress(record, "current"); err != nil {
		t.Fatal(err)
	}
	if err := PublishAddress(record, ""); err == nil {
		t.Fatal("accepted empty address")
	}
	now, err := os.Stat(record)
	if err != nil {
		t.Fatal(err)
	}
	// Truncating the visible file exposes an empty address to status readers.
	if runtime.GOOS != "windows" && (os.SameFile(first, now) || now.Mode().Perm()&0077 != 0) {
		t.Fatal("address must be published as a new private file")
	}
	if data, err := os.ReadFile(record); err != nil || string(data) != "current" {
		t.Fatalf("read %q: %v", data, err)
	}
	blocked := filepath.Join(dir, "blocked")
	if err := os.Mkdir(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	if err := PublishAddress(blocked, "other"); err == nil {
		t.Fatal("replaced a directory")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 2 {
		t.Fatalf("unexpected records after failure: %v %v", files, err)
	}
}

func TestPrivateSocketAndLock(t *testing.T) {
	dir, err := SocketDir("moki-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := PrivateDir(dir, true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if !PrivateSocket(path) {
		t.Error("socket is not private")
	}
	lock := filepath.Join(dir, "lock")
	if PrivateSocket(lock) {
		t.Error("missing file accepted")
	}
	first, err := Lock(lock)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if PrivateSocket(lock) {
		t.Error("regular file accepted as socket")
	}
	if second, err := Lock(lock); err == nil {
		second.Close()
		t.Fatal("duplicate lock")
	}
	first.Close()
	again, err := Lock(lock)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
}
