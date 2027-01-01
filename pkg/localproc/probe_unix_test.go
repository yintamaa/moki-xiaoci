//go:build unix

package localproc

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFileOwnersHonorsEarlierDeadline(t *testing.T) {
	if _, err := exec.LookPath(SystemTool("lsof")); err != nil {
		t.Skip("requires lsof")
	}
	lock := filepath.Join(t.TempDir(), "sample.lock")
	if err := os.WriteFile(lock, nil, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	for _, pid := range []int{0, os.Getpid()} {
		held, err := FileOwners(ctx, []string{lock}, pid)
		if !errors.Is(err, context.DeadlineExceeded) || held != nil {
			t.Fatalf("expected unknown owner on timeout, got %v, %v", held, err)
		}
	}
}

func TestProbeCancellationIncludesLauncherChildren(t *testing.T) {
	// The macOS Tailscale CLI can be a shell that waits for a separate
	// executable. Both processes inherit the output descriptor.
	fifo := filepath.Join(t.TempDir(), "blocked")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(fifo)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := Probe(ctx, "/bin/sh", "-c", `cat "$1" & echo ready; wait`, "probe", fifo)
	cmd.Stdout = writer
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	if err := reader.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	out := bufio.NewReader(reader)
	line, err := out.ReadString('\n')
	cancel()
	if cmd.Wait() == nil {
		t.Error("cancelled probe reported success")
	}
	if err != nil || line != "ready\n" {
		t.Fatalf("launcher failed: %q, %v", line, err)
	}
	if _, err := out.ReadByte(); err != io.EOF {
		// Unblock the child if the implementation regresses.
		if fd, e := syscall.Open(fifo, syscall.O_WRONLY|syscall.O_NONBLOCK, 0); e == nil {
			syscall.Close(fd)
		}
		t.Errorf("cancelled launcher left a child holding its pipe: %v", err)
	}
	cmd = Probe(t.Context(), "/bin/echo", "online")
	if b, err := cmd.Output(); err != nil || string(b) != "online\n" {
		t.Errorf("next probe unavailable: %q %v", b, err)
	}
}
