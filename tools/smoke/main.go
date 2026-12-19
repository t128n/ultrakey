// Command smoke is an explicit opt-in, real-device lifecycle check. It never
// runs in default CI: set ULTRAKEY_SMOKE=1 on a machine where you are
// authorized to grab/remap the selected keyboard. It exercises the local
// control path (status, pause, resume, restore), not real shortcut typing.
package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func main() {
	if os.Getenv("ULTRAKEY_SMOKE") != "1" {
		fmt.Fprintln(os.Stderr, "smoke is opt-in: set ULTRAKEY_SMOKE=1 and run on an authorized test machine.")
		os.Exit(2)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "smoke:", err)
		os.Exit(1)
	}
}

func run() error {
	tmp, err := os.MkdirTemp("", "ultrakey-smoke-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	bin := filepath.Join(tmp, "ultrakey")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-trimpath", "-o", bin, "./cmd/ultrakey")
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("build: %w", err)
	}

	env := isolatedEnv(filepath.Join(tmp, "home"))
	args := []string{"--no-tray"}
	if dev := os.Getenv("ULTRAKEY_SMOKE_DEVICE"); dev != "" {
		args = append(args, "--device", dev)
	}
	var out bytes.Buffer
	child := exec.Command(bin, args...)
	child.Env = env
	child.Stdout = &out
	child.Stderr = &out
	if err := child.Start(); err != nil {
		return fmt.Errorf("start: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()
	stopChild := func() {
		_ = child.Process.Kill()
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
		}
	}
	defer stopChild()

	statusOut, err := waitRunning(bin, env, exited)
	if err != nil {
		return fmt.Errorf("%w\nstatus output:\n%s\nprocess output:\n%s", err, statusOut, out.String())
	}
	fmt.Print(statusOut)
	if err := expectState(bin, env, "pause", "State: paused"); err != nil {
		return err
	}
	if err := expectState(bin, env, "resume", "State: running"); err != nil {
		return err
	}
	if err := expectState(bin, env, "restore", "State: paused"); err != nil {
		return err
	}
	return nil
}

func isolatedEnv(home string) []string {
	appData := filepath.Join(home, "AppData", "Roaming")
	_ = os.MkdirAll(appData, 0o700)
	_ = os.MkdirAll(filepath.Join(home, "Library", "Application Support"), 0o700)
	_ = os.MkdirAll(filepath.Join(home, ".config"), 0o700)
	repl := map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"APPDATA":         appData,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
	}
	var env []string
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if _, ok := repl[strings.ToUpper(key)]; ok {
			continue
		}
		env = append(env, item)
	}
	for k, v := range repl {
		env = append(env, k+"="+v)
	}
	return env
}

func waitRunning(bin string, env []string, exited <-chan error) (string, error) {
	var last string
	for i := 0; i < 50; i++ {
		select {
		case err := <-exited:
			return last, fmt.Errorf("process exited early: %v", err)
		default:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		cmd := exec.CommandContext(ctx, bin, "status")
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		cancel()
		last = string(out)
		if err == nil && strings.Contains(last, "State: running") {
			return last, nil
		}
		if err == nil && strings.Contains(last, "State: error") {
			return last, fmt.Errorf("backend reported setup error")
		}
		time.Sleep(100 * time.Millisecond)
	}
	return last, fmt.Errorf("timed out waiting for running state")
}

func expectState(bin string, env []string, command, want string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, command)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	fmt.Printf("$ ultrakey %s\n%s", command, out)
	if err != nil {
		return fmt.Errorf("%s failed: %w", command, err)
	}
	if !strings.Contains(string(out), want) {
		return fmt.Errorf("%s output does not contain %q", command, want)
	}
	return nil
}
