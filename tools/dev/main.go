// Command dev builds and starts Ultrakey in development mode.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func main() {
	buildOnly := flag.Bool("build-only", false, "build the development artifact without launching it")
	flag.Parse()
	if err := run(*buildOnly); err != nil {
		fmt.Fprintln(os.Stderr, "dev:", err)
		os.Exit(1)
	}
}

func run(buildOnly bool) error {
	if !buildOnly {
		if err := stopRunning(); err != nil {
			return err
		}
	}
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.Command("go", "run", "./tools/package")
		cmd.Env = append(os.Environ(), "ULTRAKEY_VERSION=dev", "MACOS_ADHOC_SIGN=1")
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build dev app: %w", err)
		}
		app := filepath.Join("dist", "Ultrakey.app")
		if buildOnly {
			fmt.Println(app)
			return nil
		}
		if err := exec.Command("open", app).Run(); err != nil {
			return fmt.Errorf("open %s: %w", app, err)
		}
		bin := filepath.Join(app, "Contents", "MacOS", "ultrakey")
		fmt.Printf("Started %s\n  status: %s status\n", app, bin)
		return nil

	case "linux", "windows":
		bin := filepath.Join("dist", "ultrakey-dev")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		if err := os.MkdirAll("dist", 0o755); err != nil {
			return err
		}
		build := exec.Command("go", "build", "-trimpath", "-ldflags", "-X main.version=dev", "-o", bin, "./cmd/ultrakey")
		build.Stdout = os.Stdout
		build.Stderr = os.Stderr
		if err := build.Run(); err != nil {
			return fmt.Errorf("build dev binary: %w", err)
		}
		if buildOnly {
			fmt.Println(bin)
			return nil
		}
		child := exec.Command(bin)
		if err := child.Start(); err != nil {
			return fmt.Errorf("start %s: %w", bin, err)
		}
		fmt.Printf("Started %s (pid %d)\n  status: %s status\n", bin, child.Process.Pid, bin)
		return nil
	default:
		return fmt.Errorf("unsupported OS %s", runtime.GOOS)
	}
}
