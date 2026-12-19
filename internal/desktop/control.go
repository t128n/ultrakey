package desktop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/t128n/ultrakey/internal/backend"
)

// Control actions exchanged over the per-user control directory.
const (
	ActionStatus      = "status"
	ActionPause       = "pause"
	ActionResume      = "resume"
	ActionRestore     = "restore"
	ActionSetTap      = "set-tap"
	ActionLoginStatus = "login-status"
	ActionSetLogin    = "set-login"
	ActionDebug       = "debug"
	ActionDebugCaps   = "debug-caps"
)

// StatusView is the complete status shown by the tray and CLI.
type StatusView struct {
	State          string         `json:"state"`
	Message        string         `json:"message,omitempty"`
	TapAction      string         `json:"tap_action"`
	LoginItem      bool           `json:"login_item"`
	LoginItemError string         `json:"login_item_error,omitempty"`
	Device         string         `json:"device,omitempty"`
	Debug          *DebugSnapshot `json:"debug,omitempty"`
}

// ControlRequest is written by the CLI into the control directory.
type ControlRequest struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Value  string `json:"value,omitempty"`
}

// ControlResponse is written back atomically for the requesting CLI.
type ControlResponse struct {
	ID     string     `json:"id"`
	OK     bool       `json:"ok"`
	Error  string     `json:"error,omitempty"`
	Status StatusView `json:"status"`
}

type controlHandler func(ctx context.Context, action, value string) (StatusView, error)

// ControlServer watches the per-user control directory for new command files.
// It performs disk I/O only on its own goroutine, never on the input loop.
type ControlServer struct {
	Dir     string
	handler controlHandler
	cancel  context.CancelFunc
	done    chan struct{}
}

// NewControlServer creates a server rooted at dir.
func NewControlServer(dir string, handler func(ctx context.Context, action, value string) (StatusView, error)) *ControlServer {
	return &ControlServer{Dir: dir, handler: handler}
}

// Start creates the directory and starts the watcher goroutine.
func (s *ControlServer) Start(parent context.Context) error {
	if s.handler == nil {
		return errors.New("desktop: control handler is nil")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("control: create %s: %w", s.Dir, err)
	}
	removeControlFiles(s.Dir)
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.done = make(chan struct{})
	go s.loop(ctx)
	return nil
}

// Close stops the watcher goroutine and removes stale control files.
func (s *ControlServer) Close() error {
	if s.cancel != nil {
		s.cancel()
		<-s.done
		s.cancel = nil
	}
	removeControlFiles(s.Dir)
	return nil
}

func (s *ControlServer) loop(ctx context.Context) {
	defer close(s.done)
	w, err := newDirWatcher(s.Dir)
	if err != nil {
		s.loopPolling(ctx)
		return
	}
	defer w.Close()
	s.poll(ctx)
	for {
		if err := w.Wait(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			// A watcher failure falls back to polling rather than stopping
			// the local control path.
			s.loopPolling(ctx)
			return
		}
		if ctx.Err() != nil {
			return
		}
		s.poll(ctx)
	}
}

func (s *ControlServer) loopPolling(ctx context.Context) {
	s.poll(ctx)
	ticker := time.NewTicker(controlPollFallback)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.poll(ctx)
		}
	}
}

func (s *ControlServer) poll(ctx context.Context) {
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}
	// ReadDir returns sorted names; deterministic processing for queued commands.
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "cmd-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		path := filepath.Join(s.Dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var req ControlRequest
		if err := json.Unmarshal(data, &req); err != nil || !validControlID(req.ID) {
			_ = os.Remove(path)
			continue
		}
		_ = os.Remove(path)

		reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		status, handlerErr := s.handler(reqCtx, req.Action, req.Value)
		cancel()
		resp := ControlResponse{
			ID:     req.ID,
			OK:     handlerErr == nil,
			Status: status,
		}
		if handlerErr != nil {
			resp.Error = handlerErr.Error()
		}
		_ = writeJSONAtomic(s.responsePath(req.ID), resp)
	}
}

func (s *ControlServer) responsePath(id string) string {
	return filepath.Join(s.Dir, "resp-"+id+".json")
}

// ControlClient submits commands to a running instance.
type ControlClient struct {
	Dir     string
	Timeout time.Duration
}

// NewControlClient creates a client rooted at dir.
func NewControlClient(dir string) *ControlClient {
	return &ControlClient{Dir: dir, Timeout: 3 * time.Second}
}

// Do sends one command and waits for its response.
func (c *ControlClient) Do(ctx context.Context, action, value string) (ControlResponse, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	id, err := randomID()
	if err != nil {
		return ControlResponse{}, fmt.Errorf("control: id: %w", err)
	}
	req := ControlRequest{ID: id, Action: action, Value: value}
	cmdPath := filepath.Join(c.Dir, "cmd-"+id+".json")
	if err := writeJSONAtomic(cmdPath, req); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ControlResponse{}, &backend.Error{Kind: backend.ErrNotRunning, Message: "Ultrakey is not running"}
		}
		return ControlResponse{}, fmt.Errorf("control: write request: %w", err)
	}
	defer func() { _ = os.Remove(cmdPath) }()

	respPath := filepath.Join(c.Dir, "resp-"+id+".json")
	checkResponse := func() (ControlResponse, bool, error) {
		data, err := os.ReadFile(respPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ControlResponse{}, false, nil
			}
			return ControlResponse{}, false, fmt.Errorf("control: read response: %w", err)
		}
		_ = os.Remove(respPath)
		var resp ControlResponse
		if err := json.Unmarshal(data, &resp); err != nil {
			return ControlResponse{}, false, fmt.Errorf("control: parse response: %w", err)
		}
		if resp.ID != id {
			return ControlResponse{}, false, errors.New("control: response id mismatch")
		}
		return resp, true, nil
	}
	timeoutErr := func() error {
		return &backend.Error{
			Kind:    backend.ErrNotRunning,
			Message: "Ultrakey is not running or not responding",
			Err:     ctx.Err(),
		}
	}

	w, werr := newDirWatcher(c.Dir)
	if werr == nil {
		defer w.Close()
	}
	if resp, ok, err := checkResponse(); err != nil {
		return ControlResponse{}, err
	} else if ok {
		return resp, nil
	}
	if werr == nil {
		for {
			if err := w.Wait(ctx); err != nil {
				if ctx.Err() != nil {
					return ControlResponse{}, timeoutErr()
				}
				break
			}
			if resp, ok, err := checkResponse(); err != nil {
				return ControlResponse{}, err
			} else if ok {
				return resp, nil
			}
		}
	}
	ticker := time.NewTicker(controlClientPollFallback)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ControlResponse{}, timeoutErr()
		case <-ticker.C:
			if resp, ok, err := checkResponse(); err != nil {
				return ControlResponse{}, err
			} else if ok {
				return resp, nil
			}
		}
	}
}

// ControlDir returns the per-user control directory under configDir.
func ControlDir(configDir string) string { return filepath.Join(configDir, "control") }

func validControlID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_':
		default:
			return false
		}
	}
	return true
}

func randomID() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func removeControlFiles(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		if strings.HasPrefix(name, "cmd-") || strings.HasPrefix(name, "resp-") || strings.HasPrefix(name, ".tmp-") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
