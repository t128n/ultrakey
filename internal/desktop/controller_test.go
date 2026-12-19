package desktop

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
	"github.com/t128n/ultrakey/internal/settings"
)

type stubAdapter struct {
	mu         sync.Mutex
	startErr   error
	pauseErr   error
	resumeErr  error
	restoreErr error
	tapErr     error
	startOpts  backend.Options
	status     backend.Status
	calls      []string
	closed     bool
	hooks      backend.Hooks
}

func (s *stubAdapter) setStatus(st backend.Status) {
	s.mu.Lock()
	s.status = st
	h := s.hooks.OnStatus
	s.mu.Unlock()
	if h != nil {
		h(st)
	}
}

func (s *stubAdapter) Start(_ context.Context, opts backend.Options, hooks backend.Hooks) error {
	s.mu.Lock()
	s.calls = append(s.calls, "start")
	s.startOpts = opts
	s.hooks = hooks
	err := s.startErr
	s.mu.Unlock()
	if err != nil {
		return err
	}
	state := backend.StateRunning
	if !opts.Enabled {
		state = backend.StatePaused
	}
	s.setStatus(backend.Status{
		State:     state,
		TapAction: opts.TapAction,
	})
	return nil
}
func (s *stubAdapter) Pause(context.Context) error {
	s.mu.Lock()
	s.calls = append(s.calls, "pause")
	err := s.pauseErr
	s.mu.Unlock()
	if err == nil {
		s.setStatus(backend.Status{State: backend.StatePaused, TapAction: s.startOpts.TapAction})
	}
	return err
}
func (s *stubAdapter) Resume(context.Context) error {
	s.mu.Lock()
	s.calls = append(s.calls, "resume")
	err := s.resumeErr
	s.mu.Unlock()
	if err == nil {
		s.setStatus(backend.Status{State: backend.StateRunning, TapAction: s.startOpts.TapAction})
	}
	return err
}
func (s *stubAdapter) Restore(context.Context) error {
	s.mu.Lock()
	s.calls = append(s.calls, "restore")
	err := s.restoreErr
	s.mu.Unlock()
	if err == nil {
		s.setStatus(backend.Status{State: backend.StatePaused, Message: "Restored to native keyboard", TapAction: s.startOpts.TapAction})
	}
	return err
}
func (s *stubAdapter) SetTapAction(_ context.Context, action engine.TapAction) error {
	s.mu.Lock()
	s.calls = append(s.calls, "tap")
	err := s.tapErr
	s.mu.Unlock()
	if err == nil {
		s.mu.Lock()
		st := s.status
		st.TapAction = action
		s.mu.Unlock()
		s.setStatus(st)
	}
	return err
}
func (s *stubAdapter) Status() backend.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}
func (s *stubAdapter) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.calls = append(s.calls, "close")
	return nil
}

func (s *stubAdapter) DebugDetails() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]string{"backend": "stub", "engine_state": "idle"}
}

type testEnv struct {
	ctrl    *Controller
	store   *settings.Store
	created []*stubAdapter
	stub    func(*stubAdapter)
	login   bool
}

func newTestEnv(t *testing.T, initial *settings.Settings) *testEnv {
	t.Helper()
	dir := t.TempDir()
	store := settings.NewStore(dir)
	if initial != nil {
		if err := store.Save(*initial); err != nil {
			t.Fatal(err)
		}
	}
	env := &testEnv{store: store}
	factory := func() backend.Adapter {
		stub := &stubAdapter{}
		if env.stub != nil {
			env.stub(stub)
		}
		env.created = append(env.created, stub)
		return stub
	}
	env.ctrl = NewController(factory, store, RunOptions{})
	env.ctrl.loginEnabled = func() (bool, error) { return env.login, nil }
	env.ctrl.setLoginItem = func(v bool) error { env.login = v; return nil }
	return env
}

func TestControllerStartDefaultsAndPersistence(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.ctrl.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if len(env.created) != 1 {
		t.Fatalf("factory calls = %d, want 1", len(env.created))
	}
	opts := env.created[0].startOpts
	if opts.TapAction != engine.TapEscape || !opts.Enabled {
		t.Fatalf("start opts = %+v, want escape+enabled", opts)
	}
	st := env.ctrl.Status()
	if st.State != "running" || st.TapAction != "escape" || st.LoginItem {
		t.Fatalf("status = %+v", st)
	}

	// Pause persists enabled=false and restart honors it.
	if err := env.ctrl.Pause(context.Background()); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	if got, err := env.store.Load(); err != nil || got.Enabled {
		t.Fatalf("saved = (%+v, %v), want enabled=false", got, err)
	}
	if st := env.ctrl.Status(); st.State != "paused" {
		t.Fatalf("paused status = %+v", st)
	}
	_ = env.ctrl.Close()

	env2 := newTestEnv(t, ptrSettings(settings.Settings{TapAction: engine.TapCapsLock, Enabled: false}))
	if err := env2.ctrl.Start(context.Background()); err != nil {
		t.Fatalf("restart Start: %v", err)
	}
	if opts := env2.created[0].startOpts; opts.Enabled || opts.TapAction != engine.TapCapsLock {
		t.Fatalf("restart opts = %+v", opts)
	}
	if st := env2.ctrl.Status(); st.State != "paused" || st.TapAction != "capslock" {
		t.Fatalf("restart status = %+v", st)
	}

	if err := env2.ctrl.Resume(context.Background()); err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if got, _ := env2.store.Load(); !got.Enabled {
		t.Fatal("Resume did not persist enabled=true")
	}
}

func ptrSettings(s settings.Settings) *settings.Settings { return &s }

func TestControllerStartErrorAndRetry(t *testing.T) {
	env := newTestEnv(t, nil)
	env.stub = func(s *stubAdapter) {
		if len(env.created) == 0 {
			s.startErr = backend.SetupError(backend.ErrPermission, "Accessibility permission required")
		}
	}
	err := env.ctrl.Start(context.Background())
	if err == nil || !errors.Is(err, backend.ErrPermission) {
		t.Fatalf("Start error = %v, want permission", err)
	}
	st := env.ctrl.Status()
	if st.State != "error" || !strings.Contains(st.Message, "Accessibility permission required") {
		t.Fatalf("error status = %+v", st)
	}
	if !env.created[0].closed {
		t.Fatal("failed adapter was not closed")
	}
	if err := env.ctrl.Pause(context.Background()); !errors.Is(err, backend.ErrNotRunning) {
		t.Fatalf("Pause in error = %v, want ErrNotRunning", err)
	}
	if err := env.ctrl.SetTapAction(context.Background(), engine.TapCapsLock); err != nil {
		t.Fatalf("SetTapAction(CapsLock) while setup failed: %v", err)
	}
	// Resume retries and starts a fresh adapter once permission is fixed.
	if err := env.ctrl.Resume(context.Background()); err != nil {
		t.Fatalf("Resume retry: %v", err)
	}
	if len(env.created) != 2 {
		t.Fatalf("adapters created = %d, want 2", len(env.created))
	}
	if opts := env.created[1].startOpts; opts.TapAction != engine.TapCapsLock {
		t.Fatalf("retry start opts = %+v, want CapsLock tap", opts)
	}
	if st := env.ctrl.Status(); st.State != "running" || st.Message != "" || st.TapAction != "capslock" {
		t.Fatalf("recovered status = %+v", st)
	}
}

func TestControllerResumeNotNeutralSurfacesMessage(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.ctrl.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.Pause(context.Background()); err != nil {
		t.Fatal(err)
	}
	env.created[0].mu.Lock()
	env.created[0].resumeErr = backend.SetupError(backend.ErrNotNeutral, "Release all keys, then choose Resume.")
	env.created[0].mu.Unlock()
	if err := env.ctrl.Resume(context.Background()); err == nil {
		t.Fatal("Resume succeeded, want error")
	}
	st := env.ctrl.Status()
	if st.State != "paused" || !strings.Contains(st.Message, "Release all keys") {
		t.Fatalf("status = %+v", st)
	}
	env.created[0].mu.Lock()
	env.created[0].resumeErr = nil
	env.created[0].mu.Unlock()
	if err := env.ctrl.Resume(context.Background()); err != nil {
		t.Fatalf("Resume second try: %v", err)
	}
	if st := env.ctrl.Status(); st.Message != "" || st.State != "running" {
		t.Fatalf("status after retry = %+v", st)
	}
}

func TestControllerRestoreAndTapAndLogin(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.ctrl.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.Restore(context.Background()); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if st := env.ctrl.Status(); st.State != "paused" || !strings.Contains(st.Message, "Restored") {
		t.Fatalf("restore status = %+v", st)
	}
	if got, _ := env.store.Load(); got.Enabled {
		t.Fatal("Restore did not persist enabled=false")
	}

	// Unsupported tap action is rejected without changing persisted settings.
	env.created[0].mu.Lock()
	env.created[0].tapErr = backend.SetupError(backend.ErrUnsupported, "Tap action unavailable on this backend")
	env.created[0].mu.Unlock()
	if err := env.ctrl.SetTapAction(context.Background(), engine.TapCapsLock); !errors.Is(err, backend.ErrUnsupported) {
		t.Fatalf("SetTapAction error = %v, want ErrUnsupported", err)
	}
	if got, _ := env.store.Load(); got.TapAction != engine.TapEscape {
		t.Fatalf("tap persisted despite error: %+v", got)
	}
	env.created[0].mu.Lock()
	env.created[0].tapErr = nil
	env.created[0].mu.Unlock()
	if err := env.ctrl.SetTapAction(context.Background(), engine.TapCapsLock); err != nil {
		t.Fatalf("SetTapAction caps: %v", err)
	}
	if got, _ := env.store.Load(); got.TapAction != engine.TapCapsLock {
		t.Fatalf("tap not persisted: %+v", got)
	}

	if err := env.ctrl.SetLoginItem(true); err != nil {
		t.Fatalf("SetLoginItem: %v", err)
	}
	if st := env.ctrl.Status(); !st.LoginItem {
		t.Fatalf("status login = false, want true")
	}
}

func TestControllerCorruptSettingsRecoversOnRetry(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := errWriteFile(env.store.Path(), "{bad"); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.Start(context.Background()); err == nil {
		t.Fatal("Start with corrupt settings succeeded")
	}
	st := env.ctrl.Status()
	if st.State != "error" || !strings.Contains(st.Message, "settings") {
		t.Fatalf("status = %+v", st)
	}
	if len(env.created) != 0 {
		t.Fatalf("adapter started with corrupt settings")
	}
	if err := errWriteFile(env.store.Path(), `{"tap_action":"escape","enabled":false}`); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.Retry(context.Background()); err != nil {
		t.Fatalf("Retry: %v", err)
	}
	if st := env.ctrl.Status(); st.State != "paused" || st.Message != "" {
		t.Fatalf("status after retry = %+v", st)
	}
}

func TestControllerHandleControl(t *testing.T) {
	env := newTestEnv(t, nil)
	if err := env.ctrl.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, err := env.ctrl.HandleControl(ctx, ActionStatus, "")
	if err != nil || st.State != "running" {
		t.Fatalf("status control = (%+v, %v)", st, err)
	}
	if st, err = env.ctrl.HandleControl(ctx, ActionPause, ""); err != nil || st.State != "paused" {
		t.Fatalf("pause control = (%+v, %v)", st, err)
	}
	if st, err = env.ctrl.HandleControl(ctx, ActionResume, ""); err != nil || st.State != "running" {
		t.Fatalf("resume control = (%+v, %v)", st, err)
	}
	if st, err = env.ctrl.HandleControl(ctx, ActionSetTap, "capslock"); err != nil || st.TapAction != "capslock" {
		t.Fatalf("set-tap control = (%+v, %v)", st, err)
	}
	if _, err = env.ctrl.HandleControl(ctx, ActionSetTap, "bogus"); err == nil {
		t.Fatal("set-tap bogus succeeded")
	}
	if st, err = env.ctrl.HandleControl(ctx, ActionSetLogin, "on"); err != nil || !st.LoginItem {
		t.Fatalf("set-login on = (%+v, %v)", st, err)
	}
	if st, err = env.ctrl.HandleControl(ctx, ActionSetLogin, "off"); err != nil || st.LoginItem {
		t.Fatalf("set-login off = (%+v, %v)", st, err)
	}
	if _, err = env.ctrl.HandleControl(ctx, ActionSetLogin, "maybe"); err == nil {
		t.Fatal("set-login maybe succeeded")
	}
	if _, err = env.ctrl.HandleControl(ctx, "nope", ""); err == nil {
		t.Fatal("unknown action succeeded")
	}
	dbg, err := env.ctrl.HandleControl(ctx, ActionDebug, "")
	if err != nil || dbg.Debug == nil {
		t.Fatalf("debug control = (%+v, %v)", dbg, err)
	}
	snap := *dbg.Debug
	if !snap.Running || snap.Backend.State != "running" || snap.Settings.TapAction != "capslock" || !snap.Settings.Enabled {
		t.Fatalf("debug snapshot = %+v", snap)
	}
	if snap.ConfigDir != env.store.Dir || snap.SettingsFile != env.store.Path() {
		t.Fatalf("debug paths = %q / %q", snap.ConfigDir, snap.SettingsFile)
	}
	if snap.Details == nil {
		t.Fatalf("debug details missing")
	}
	if txt := DebugText(snap); !strings.Contains(txt, "backend: state=running") || !strings.Contains(txt, "settings: tap=capslock enabled=true") {
		t.Fatalf("DebugText =\n%s", txt)
	}
}

func errWriteFile(path, content string) error {
	return writeTestFile(path, content)
}
