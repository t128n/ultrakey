package desktop

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/engine"
	"github.com/t128n/ultrakey/internal/settings"
)

// AdapterFactory creates a fresh platform adapter for a start or retry.
type AdapterFactory func() backend.Adapter

// RunOptions are process-level options applied to every adapter start.
type RunOptions struct {
	Device                 string
	EnablePermissionWizard bool
	Version                string
}

// Controller owns the adapter lifecycle, persisted settings, and OS login
// item state shared by the tray and local control path.
type Controller struct {
	factory AdapterFactory
	store   *settings.Store
	runOpts RunOptions

	opMu sync.Mutex
	mu   sync.Mutex

	ctx           context.Context
	adapter       backend.Adapter
	backendStatus backend.Status
	cfg           settings.Settings
	setupErr      string
	actionErr     string
	closed        bool
	updates       chan struct{}
	loginEnabled  func() (bool, error)
	setLoginItem  func(bool) error
	permCancel    context.CancelFunc
}

// NewController creates a controller. Call Start before serving controls.
func NewController(factory AdapterFactory, store *settings.Store, opts RunOptions) *Controller {
	return &Controller{
		factory:      factory,
		store:        store,
		runOpts:      opts,
		cfg:          settings.Default(),
		updates:      make(chan struct{}, 1),
		loginEnabled: LoginItemEnabled,
		setLoginItem: SetLoginItem,
	}
}

// Start loads persisted settings and starts the adapter. A setup error is
// recorded in Status rather than preventing the tray/control path from
// running; the error is also returned for callers that want to print it.
func (c *Controller) Start(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	c.ctx = ctx
	c.mu.Unlock()
	return c.startLocked(ctx)
}

func (c *Controller) startLocked(ctx context.Context) error {
	cfg, err := c.store.Load()
	if err != nil {
		c.mu.Lock()
		c.cfg = settings.Default()
		c.cfg.Enabled = false
		c.setupErr = err.Error()
		c.actionErr = ""
		c.backendStatus = backend.Status{}
		c.mu.Unlock()
		c.notify()
		return err
	}
	c.mu.Lock()
	c.cfg = cfg
	adapter := c.factory()
	c.adapter = adapter
	opts := backend.Options{
		TapAction: cfg.TapAction,
		Enabled:   cfg.Enabled,
		Device:    c.runOpts.Device,
	}
	c.mu.Unlock()

	err = adapter.Start(ctx, opts, backend.Hooks{OnStatus: c.onBackendStatus})
	if err != nil {
		_ = adapter.Close()
		c.mu.Lock()
		if c.adapter == adapter {
			c.adapter = nil
		}
		c.setupErr = err.Error()
		c.actionErr = ""
		c.backendStatus = backend.Status{State: backend.StateError, Message: err.Error(), TapAction: cfg.TapAction}
		c.mu.Unlock()
		if c.runOpts.EnablePermissionWizard {
			if kind, ok := permissionKindForError(err); ok {
				c.activatePermissionWizard(kind)
			}
		}
		c.notify()
		return err
	}

	status := adapter.Status()
	c.cancelPermissionWatch()
	c.mu.Lock()
	c.setupErr = ""
	c.actionErr = ""
	c.backendStatus = status
	c.mu.Unlock()
	c.notify()
	return nil
}

// activatePermissionWizard opens the native macOS drag-and-drop guidance for a
// privacy pane and retries the adapter as soon as the OS reports access.
func (c *Controller) activatePermissionWizard(kind PermissionKind) {
	if !permissionWizardSupported() || permissionGranted(kind) {
		return
	}
	c.mu.Lock()
	if c.permCancel != nil {
		c.permCancel()
		c.permCancel = nil
	}
	lifeCtx := c.ctx
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return
	}
	showPermissionWizard(kind)
	if lifeCtx == nil {
		lifeCtx = context.Background()
	}
	watchCtx, cancel := context.WithCancel(lifeCtx)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		cancel()
		hidePermissionWizard()
		return
	}
	c.permCancel = cancel
	c.mu.Unlock()
	go c.watchPermission(watchCtx, kind)
}

func (c *Controller) watchPermission(ctx context.Context, kind PermissionKind) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !permissionGranted(kind) {
				continue
			}
			hidePermissionWizard()
			_ = c.Resume(context.Background())
			return
		}
	}
}

func (c *Controller) cancelPermissionWatch() {
	c.mu.Lock()
	cancel := c.permCancel
	c.permCancel = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	hidePermissionWizard()
}

// Retry reloads settings and starts a fresh adapter after a setup error.
func (c *Controller) Retry(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.retryLocked(ctx)
}

func (c *Controller) retryLocked(ctx context.Context) error {
	c.mu.Lock()
	old := c.adapter
	c.adapter = nil
	lifeCtx := c.ctx
	c.mu.Unlock()
	if lifeCtx == nil {
		lifeCtx = ctx
	}
	if old != nil {
		_ = old.Close()
	}
	return c.startLocked(lifeCtx)
}

func (c *Controller) onBackendStatus(status backend.Status) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.backendStatus = status
	c.mu.Unlock()
	c.notify()
}

func (c *Controller) notify() {
	select {
	case c.updates <- struct{}{}:
	default:
	}
}

// Updates signals that Status may have changed. The channel is buffered.
func (c *Controller) Updates() <-chan struct{} { return c.updates }

// Pause suspends remapping and persists the disabled state.
func (c *Controller) Pause(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	adapter := c.adapter
	c.mu.Unlock()
	if adapter == nil {
		return c.notRunningErr()
	}
	if err := adapter.Pause(ctx); err != nil {
		c.setActionErr(err.Error())
		c.notify()
		return err
	}
	c.mu.Lock()
	c.cfg.Enabled = false
	c.actionErr = ""
	cfg := c.cfg
	c.mu.Unlock()
	defer c.notify()
	if err := c.store.Save(cfg); err != nil {
		c.setActionErr(err.Error())
		return err
	}
	return nil
}

// Resume clears suspension or retries setup when no adapter is running.
func (c *Controller) Resume(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	adapter := c.adapter
	status := c.backendStatus
	c.mu.Unlock()
	if adapter == nil || status.State == backend.StateError {
		return c.retryLocked(ctx)
	}
	if err := adapter.Resume(ctx); err != nil {
		c.setActionErr(err.Error())
		c.notify()
		return err
	}
	c.mu.Lock()
	c.cfg.Enabled = true
	c.actionErr = ""
	cfg := c.cfg
	c.mu.Unlock()
	defer c.notify()
	if err := c.store.Save(cfg); err != nil {
		c.setActionErr(err.Error())
		return err
	}
	return nil
}

// Restore releases remapping and native resources, persisting disabled state
// so the next launch starts from ordinary keyboard behavior.
func (c *Controller) Restore(ctx context.Context) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	adapter := c.adapter
	c.mu.Unlock()
	if adapter == nil {
		return c.notRunningErr()
	}
	if err := adapter.Restore(ctx); err != nil {
		c.setActionErr(err.Error())
		c.notify()
		return err
	}
	c.mu.Lock()
	c.cfg.Enabled = false
	c.actionErr = ""
	cfg := c.cfg
	c.mu.Unlock()
	defer c.notify()
	if err := c.store.Save(cfg); err != nil {
		c.setActionErr(err.Error())
		return err
	}
	return nil
}

// SetTapAction applies the tap action to the running adapter and persists it.
func (c *Controller) SetTapAction(ctx context.Context, action engine.TapAction) error {
	if action != engine.TapEscape && action != engine.TapCapsLock {
		return fmt.Errorf("settings: invalid tap action %d", action)
	}
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	adapter := c.adapter
	c.mu.Unlock()
	if adapter != nil {
		if err := adapter.SetTapAction(ctx, action); err != nil {
			c.setActionErr(err.Error())
			c.notify()
			return err
		}
	}
	c.mu.Lock()
	c.cfg.TapAction = action
	c.actionErr = ""
	cfg := c.cfg
	c.mu.Unlock()
	defer c.notify()
	if err := c.store.Save(cfg); err != nil {
		c.setActionErr(err.Error())
		return err
	}
	return nil
}

// SetLoginItem toggles the OS launch-at-login entry.
func (c *Controller) SetLoginItem(enabled bool) error {
	if err := c.setLoginItem(enabled); err != nil {
		c.setActionErr(err.Error())
		c.notify()
		return err
	}
	c.clearActionErr()
	c.notify()
	return nil
}

// Status composes a consistent snapshot for the tray and CLI.
func (c *Controller) Status() StatusView {
	c.mu.Lock()
	st := c.backendStatus
	cfg := c.cfg
	setupErr := c.setupErr
	actionErr := c.actionErr
	closed := c.closed
	c.mu.Unlock()

	state := st.State
	if closed {
		state = backend.StateStopped
	}
	if state == "" {
		state = backend.StateStopped
	}
	message := st.Message
	if setupErr != "" {
		state = backend.StateError
		message = setupErr
	}
	if actionErr != "" {
		if message == "" {
			message = actionErr
		} else {
			message = message + "; " + actionErr
		}
	}

	loginItem, loginErr := c.loginEnabled()
	view := StatusView{
		State:     string(state),
		Message:   message,
		TapAction: settings.TapActionString(cfg.TapAction),
		LoginItem: loginItem,
		Device:    st.Device,
	}
	if loginErr != nil {
		view.LoginItemError = loginErr.Error()
	}
	return view
}

// HandleControl processes one local control command.
func (c *Controller) HandleControl(ctx context.Context, action, value string) (StatusView, error) {
	switch action {
	case ActionStatus, ActionLoginStatus:
		return c.Status(), nil
	case ActionDebug:
		view := c.Status()
		snap := c.DebugSnapshot()
		view.Debug = &snap
		return view, nil
	case ActionDebugCaps:
		if c.runOpts.Version != "dev" {
			return c.Status(), fmt.Errorf("debug-caps is only available in dev builds")
		}
		var pressed bool
		switch value {
		case "down":
			pressed = true
		case "up":
			pressed = false
		default:
			return c.Status(), fmt.Errorf("debug-caps expects down or up")
		}
		c.mu.Lock()
		adapter := c.adapter
		c.mu.Unlock()
		if adapter == nil {
			return c.Status(), fmt.Errorf("no running adapter")
		}
		injector, ok := adapter.(backend.DebugInputInjector)
		if !ok {
			return c.Status(), fmt.Errorf("adapter does not support debug-caps")
		}
		return c.Status(), injector.DebugInjectCaps(pressed)
	case ActionPause:
		err := c.Pause(ctx)
		return c.Status(), err
	case ActionResume:
		err := c.Resume(ctx)
		return c.Status(), err
	case ActionRestore:
		err := c.Restore(ctx)
		return c.Status(), err
	case ActionSetTap:
		parsed, err := settings.ParseTapAction(value)
		if err == nil {
			err = c.SetTapAction(ctx, parsed)
		}
		return c.Status(), err
	case ActionSetLogin:
		enabled, err := parseSwitch(value)
		if err == nil {
			err = c.SetLoginItem(enabled)
		}
		return c.Status(), err
	default:
		return c.Status(), fmt.Errorf("control: unknown action %q", action)
	}
}

// Close stops the adapter and releases native resources.
func (c *Controller) Close() error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	c.closed = true
	adapter := c.adapter
	c.adapter = nil
	c.mu.Unlock()
	c.cancelPermissionWatch()
	var err error
	if adapter != nil {
		err = adapter.Close()
	}
	c.notify()
	return err
}

func (c *Controller) setActionErr(message string) {
	c.mu.Lock()
	c.actionErr = message
	c.mu.Unlock()
}

func (c *Controller) clearActionErr() {
	c.mu.Lock()
	c.actionErr = ""
	c.mu.Unlock()
}

func (c *Controller) notRunningErr() error {
	c.mu.Lock()
	setupErr := c.setupErr
	c.mu.Unlock()
	msg := "Ultrakey input is not running"
	if setupErr != "" {
		msg = setupErr
	}
	return &backend.Error{Kind: backend.ErrNotRunning, Message: msg}
}

func parseSwitch(s string) (bool, error) {
	switch s {
	case "on", "true", "1", "enable", "enabled":
		return true, nil
	case "off", "false", "0", "disable", "disabled":
		return false, nil
	default:
		return false, fmt.Errorf("expected on or off, got %q", s)
	}
}
