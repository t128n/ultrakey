// Command ultrakey runs the Ultrakey remapper and provides local status and
// control commands for desktops where the tray is not visible.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/desktop"
	"github.com/t128n/ultrakey/internal/engine"
	"github.com/t128n/ultrakey/internal/settings"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return runForeground(nil, stdout, stderr)
	}
	switch args[0] {
	case "-h", "--help", "help":
		printUsage(stdout)
		return 0
	case "-version", "--version", "version":
		fmt.Fprintf(stdout, "ultrakey %s\n", version)
		return 0
	case "run":
		return runForeground(args[1:], stdout, stderr)
	case "status":
		return cmdStatus(stdout, stderr)
	case "pause":
		return cmdAction(desktop.ActionPause, stdout, stderr)
	case "resume":
		return cmdAction(desktop.ActionResume, stdout, stderr)
	case "restore":
		return cmdRestore(stdout, stderr)
	case "tap":
		return cmdTap(args[1:], stdout, stderr)
	case "login":
		return cmdLogin(args[1:], stdout, stderr)
	case "debug":
		return cmdDebug(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(args[0], "-") {
			return runForeground(args, stdout, stderr)
		}
		fmt.Fprintf(stderr, "ultrakey: unknown command %q\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func runForeground(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	device := fs.String("device", "", "Linux input device path (default: auto-select one keyboard)")
	noTray := fs.Bool("no-tray", false, "Run without the tray and use local commands only")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "ultrakey: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	if *device == "" {
		*device = os.Getenv("ULTRAKEY_DEVICE")
	}

	cfgDir, err := settings.DefaultDir()
	if err != nil {
		fmt.Fprintln(stderr, "ultrakey:", err)
		return 1
	}
	lock, err := desktop.AcquireInstanceLock(filepath.Join(cfgDir, "instance.lock"))
	if err != nil {
		if errors.Is(err, desktop.ErrAlreadyRunning) {
			fmt.Fprintln(stderr, "Ultrakey is already running.")
		} else {
			fmt.Fprintln(stderr, "ultrakey:", err)
		}
		return 1
	}
	defer func() { _ = lock.Release() }()

	store := settings.NewStore(cfgDir)
	ctrl := desktop.NewController(newAdapter, store, desktop.RunOptions{
		Device:                 *device,
		EnablePermissionWizard: runtime.GOOS == "darwin",
		Version:                version,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := ctrl.Start(ctx); err != nil {
		fmt.Fprintln(stderr, "ultrakey:", err)
	}

	server := desktop.NewControlServer(desktop.ControlDir(cfgDir), ctrl.HandleControl)
	if err := server.Start(ctx); err != nil {
		fmt.Fprintln(stderr, "ultrakey:", err)
		_ = ctrl.Close()
		return 1
	}

	useTray := !*noTray && desktop.CanTray()
	if useTray && runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		useTray = false
	}
	if useTray {
		devMode := version == "dev" || os.Getenv("ULTRAKEY_DEBUG") == "1"
		desktop.RunTray(ctx, ctrl, devMode)
	} else {
		<-ctx.Done()
	}

	_ = server.Close()
	_ = ctrl.Close()
	return 0
}

func cmdStatus(stdout, stderr io.Writer) int {
	client := desktop.NewControlClient(controlDir())
	resp, err := client.Do(context.Background(), desktop.ActionStatus, "")
	if err != nil {
		fmt.Fprintln(stderr, "ultrakey:", err)
		return 1
	}
	if !resp.OK {
		fmt.Fprintln(stderr, "ultrakey:", resp.Error)
		return 1
	}
	printStatus(stdout, resp.Status)
	return 0
}

func cmdAction(action string, stdout, stderr io.Writer) int {
	client := desktop.NewControlClient(controlDir())
	resp, err := client.Do(context.Background(), action, "")
	if err != nil {
		fmt.Fprintln(stderr, "ultrakey:", err)
		return 1
	}
	if !resp.OK {
		fmt.Fprintln(stderr, "ultrakey:", resp.Error)
		return 1
	}
	printStatus(stdout, resp.Status)
	return 0
}

func cmdRestore(stdout, stderr io.Writer) int {
	client := desktop.NewControlClient(controlDir())
	resp, err := client.Do(context.Background(), desktop.ActionRestore, "")
	if err != nil {
		if errors.Is(err, backend.ErrNotRunning) {
			fmt.Fprintln(stdout, "Ultrakey is not running; the keyboard is already native.")
			return 0
		}
		fmt.Fprintln(stderr, "ultrakey:", err)
		return 1
	}
	if !resp.OK {
		fmt.Fprintln(stderr, "ultrakey:", resp.Error)
		return 1
	}
	printStatus(stdout, resp.Status)
	return 0
}

func cmdTap(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: ultrakey tap escape|capslock")
		return 2
	}
	action, err := settings.ParseTapAction(args[0])
	if err != nil {
		fmt.Fprintln(stderr, "ultrakey: tap action must be escape or capslock")
		return 2
	}
	value := settings.TapActionString(action)
	client := desktop.NewControlClient(controlDir())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	resp, err := client.Do(ctx, desktop.ActionSetTap, value)
	if err != nil {
		if !errors.Is(err, backend.ErrNotRunning) {
			fmt.Fprintln(stderr, "ultrakey:", err)
			return 1
		}
		if err := saveTapSetting(action); err != nil {
			fmt.Fprintln(stderr, "ultrakey:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Tap action: %s\n", prettyTap(value))
		return 0
	}
	if !resp.OK {
		fmt.Fprintln(stderr, "ultrakey:", resp.Error)
		return 1
	}
	printStatus(stdout, resp.Status)
	return 0
}

func cmdLogin(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: ultrakey login on|off|status")
		return 2
	}
	switch args[0] {
	case "status":
		enabled, err := desktop.LoginItemEnabled()
		if err != nil {
			fmt.Fprintln(stderr, "ultrakey:", err)
			return 1
		}
		fmt.Fprintf(stdout, "Launch at login: %s\n", onOff(enabled))
		return 0
	case "on", "off":
		value := args[0]
		client := desktop.NewControlClient(controlDir())
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		resp, err := client.Do(ctx, desktop.ActionSetLogin, value)
		if err == nil {
			if !resp.OK {
				fmt.Fprintln(stderr, "ultrakey:", resp.Error)
				return 1
			}
			fmt.Fprintf(stdout, "Launch at login: %s\n", onOff(resp.Status.LoginItem))
			return 0
		}
		if !errors.Is(err, backend.ErrNotRunning) {
			fmt.Fprintln(stderr, "ultrakey:", err)
			return 1
		}
		if err := desktop.SetLoginItem(value == "on"); err != nil {
			fmt.Fprintln(stderr, "ultrakey:", err)
			return 1
		}
		enabled, _ := desktop.LoginItemEnabled()
		fmt.Fprintf(stdout, "Launch at login: %s\n", onOff(enabled))
		return 0
	default:
		fmt.Fprintln(stderr, "usage: ultrakey login on|off|status")
		return 2
	}
}

func cmdDebug(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("debug", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "ultrakey: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	var snap desktop.DebugSnapshot
	client := desktop.NewControlClient(controlDir())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	resp, err := client.Do(ctx, desktop.ActionDebug, "")
	cancel()
	switch {
	case err != nil && errors.Is(err, backend.ErrNotRunning):
		snap = desktop.LocalDebugSnapshot(version)
	case err != nil:
		fmt.Fprintln(stderr, "ultrakey:", err)
		return 1
	case !resp.OK && strings.Contains(strings.ToLower(resp.Error), "unknown action"):
		fallback, ok := debugFallbackStatus(client)
		if !ok {
			fmt.Fprintln(stderr, "ultrakey:", resp.Error)
			return 1
		}
		snap = fallback
	case !resp.OK:
		fmt.Fprintln(stderr, "ultrakey:", resp.Error)
		return 1
	case resp.Status.Debug != nil:
		snap = *resp.Status.Debug
	default:
		fmt.Fprintln(stderr, "ultrakey: running instance did not return debug data")
		return 1
	}
	if *asJSON {
		data, err := json.MarshalIndent(snap, "", "  ")
		if err != nil {
			fmt.Fprintln(stderr, "ultrakey:", err)
			return 1
		}
		fmt.Fprintln(stdout, string(data))
		return 0
	}
	fmt.Fprint(stdout, desktop.DebugText(snap))
	return 0
}

func debugFallbackStatus(client *desktop.ControlClient) (desktop.DebugSnapshot, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	resp, err := client.Do(ctx, desktop.ActionStatus, "")
	if err != nil || !resp.OK {
		return desktop.DebugSnapshot{}, false
	}
	snap := desktop.LocalDebugSnapshot(version)
	snap.Running = true
	snap.Warning = "running instance is an older build without the debug action; restart Ultrakey for the full snapshot"
	snap.Backend.State = resp.Status.State
	snap.Backend.Message = resp.Status.Message
	snap.Backend.Device = resp.Status.Device
	snap.Backend.TapAction = resp.Status.TapAction
	snap.Settings.TapAction = resp.Status.TapAction
	snap.LoginItem = resp.Status.LoginItem
	snap.LoginItemError = resp.Status.LoginItemError
	return snap, true
}

func saveTapSetting(action engine.TapAction) error {
	cfgDir, err := settings.DefaultDir()
	if err != nil {
		return err
	}
	store := settings.NewStore(cfgDir)
	st, err := store.Load()
	if err != nil {
		st = settings.Default()
	}
	st.TapAction = action
	return store.Save(st)
}

func controlDir() string {
	cfgDir, err := settings.DefaultDir()
	if err != nil {
		return filepath.Join(os.TempDir(), "Ultrakey", "control")
	}
	return desktop.ControlDir(cfgDir)
}

func printStatus(w io.Writer, v desktop.StatusView) {
	fmt.Fprintf(w, "State: %s\n", v.State)
	if v.Message != "" {
		fmt.Fprintf(w, "Message: %s\n", v.Message)
	}
	fmt.Fprintf(w, "Tap action: %s\n", prettyTap(v.TapAction))
	fmt.Fprintf(w, "Launch at login: %s\n", onOff(v.LoginItem))
	if v.LoginItemError != "" {
		fmt.Fprintf(w, "Launch at login error: %s\n", v.LoginItemError)
	}
	if v.Device != "" {
		fmt.Fprintf(w, "Keyboard: %s\n", v.Device)
	}
}

func prettyTap(s string) string {
	switch s {
	case "escape":
		return "Escape"
	case "capslock":
		return "Caps Lock"
	default:
		return s
	}
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `Ultrakey — hold Caps Lock to add a shortcut modifier chord.

Usage:
  ultrakey [run] [--device PATH] [--no-tray]   Run the remapper and tray
  ultrakey status                              Show running state
  ultrakey pause | resume | restore            Control a running instance
  ultrakey tap escape|capslock                 Choose solo-tap action
  ultrakey login on|off|status                 Manage launch at login
  ultrakey debug [--json]                      Print internals (headless-friendly)
  ultrakey version                             Print version

Local commands work without a visible tray on Linux.
`)
}
