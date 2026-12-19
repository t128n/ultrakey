package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/t128n/ultrakey/internal/backend"
)

func writeTestFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o600)
}

func TestControlRoundTrip(t *testing.T) {
	dir := ControlDir(t.TempDir())
	server := NewControlServer(dir, func(ctx context.Context, action, value string) (StatusView, error) {
		switch action {
		case "status":
			return StatusView{State: "running", TapAction: "escape"}, nil
		case "pause":
			return StatusView{State: "paused", TapAction: "escape"}, nil
		case "fail":
			return StatusView{State: "error"}, errors.New("boom")
		default:
			return StatusView{}, errors.New("unknown")
		}
	})
	if err := server.Start(context.Background()); err != nil {
		t.Fatalf("server Start: %v", err)
	}
	defer server.Close()

	client := NewControlClient(dir)
	client.Timeout = time.Second
	resp, err := client.Do(context.Background(), "status", "")
	if err != nil {
		t.Fatalf("Do status: %v", err)
	}
	if !resp.OK || resp.Status.State != "running" {
		t.Fatalf("status resp = %+v", resp)
	}
	resp, err = client.Do(context.Background(), "pause", "")
	if err != nil || !resp.OK || resp.Status.State != "paused" {
		t.Fatalf("pause resp = (%+v, %v)", resp, err)
	}
	resp, err = client.Do(context.Background(), "fail", "")
	if err != nil || resp.OK || resp.Error != "boom" {
		t.Fatalf("fail resp = (%+v, %v)", resp, err)
	}
	resp, err = client.Do(context.Background(), "unknown", "")
	if err != nil || resp.OK || resp.Error == "" {
		t.Fatalf("unknown resp = (%+v, %v)", resp, err)
	}

	// No control files should remain after responses are read.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "cmd-") || strings.HasPrefix(entry.Name(), "resp-") {
			t.Fatalf("stale control file %s", entry.Name())
		}
	}
}

func TestControlNotRunning(t *testing.T) {
	dir := ControlDir(t.TempDir())
	client := NewControlClient(dir)
	client.Timeout = 150 * time.Millisecond
	start := time.Now()
	_, err := client.Do(context.Background(), "status", "")
	if !errors.Is(err, backend.ErrNotRunning) {
		t.Fatalf("error = %v, want ErrNotRunning", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("not-running wait took too long: %v", time.Since(start))
	}
}

func TestControlServerSerializesRequests(t *testing.T) {
	dir := ControlDir(t.TempDir())
	var mu sync.Mutex
	count := 0
	server := NewControlServer(dir, func(ctx context.Context, action, value string) (StatusView, error) {
		mu.Lock()
		count++
		mu.Unlock()
		return StatusView{State: action, Message: value}, nil
	})
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client := NewControlClient(dir)
	client.Timeout = 2 * time.Second
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := client.Do(context.Background(), "status", "")
			if err != nil {
				errs <- err
				return
			}
			if !resp.OK {
				errs <- errors.New(resp.Error)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Do: %v", err)
	}
	mu.Lock()
	got := count
	mu.Unlock()
	if got != 4 {
		t.Fatalf("handled %d requests, want 4", got)
	}
}

func TestControlRejectsInvalidRequestID(t *testing.T) {
	dir := ControlDir(t.TempDir())
	server := NewControlServer(dir, func(ctx context.Context, action, value string) (StatusView, error) {
		return StatusView{}, errors.New("should not be called")
	})
	if err := server.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	bad := filepath.Join(dir, "cmd-bad.json")
	if err := os.WriteFile(bad, []byte(`{"id":"../evil","action":"status"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)
	if _, err := os.Stat(bad); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid command was not removed: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "resp-") {
			t.Fatalf("response written for invalid id: %s", entry.Name())
		}
	}
}
