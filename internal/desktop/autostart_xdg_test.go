package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestXDGExecQuote(t *testing.T) {
	got := xdgExecQuote(`/Applications/My App/ultrakey "x" $HOME 100% \ `)
	want := `"/Applications/My App/ultrakey \"x\" \$HOME 100%% \\ "`
	if got != want {
		t.Fatalf("quote = %q, want %q", got, want)
	}
}

func TestXDGSetAndReadAutostart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "autostart", "ultrakey.desktop")
	enabled, err := xdgAutostartEnabled(path)
	if err != nil || enabled {
		t.Fatalf("missing entry = (%v, %v), want (false, nil)", enabled, err)
	}
	if err := xdgSetAutostart(path, "/opt/Ultra key/ultrakey", true); err != nil {
		t.Fatalf("set true: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read entry: %v", err)
	}
	if !strings.Contains(string(data), `Exec="/opt/Ultra key/ultrakey"`) {
		t.Fatalf("entry missing quoted Exec:\n%s", data)
	}
	enabled, err = xdgAutostartEnabled(path)
	if err != nil || !enabled {
		t.Fatalf("enabled = (%v, %v), want (true, nil)", enabled, err)
	}
	if err := xdgSetAutostart(path, "/opt/Ultra key/ultrakey", false); err != nil {
		t.Fatalf("set false: %v", err)
	}
	enabled, err = xdgAutostartEnabled(path)
	if err != nil || enabled {
		t.Fatalf("disabled = (%v, %v), want (false, nil)", enabled, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("entry still exists after disable: %v", err)
	}
}

func TestXDGDisabledFlags(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ultrakey.desktop")
	if err := os.WriteFile(path, []byte("[Desktop Entry]\nHidden=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if enabled, err := xdgAutostartEnabled(path); err != nil || enabled {
		t.Fatalf("Hidden=true = (%v, %v), want false", enabled, err)
	}
	if err := os.WriteFile(path, []byte("[Desktop Entry]\nX-GNOME-Autostart-enabled=false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if enabled, err := xdgAutostartEnabled(path); err != nil || enabled {
		t.Fatalf("gnome disabled = (%v, %v), want false", enabled, err)
	}
}

func TestQuoteWindowsRun(t *testing.T) {
	got := quoteWindowsRun(`C:\Program Files\Ultrakey\ultrakey.exe`)
	want := `"C:\Program Files\Ultrakey\ultrakey.exe"`
	if got != want {
		t.Fatalf("quote = %q, want %q", got, want)
	}
}
