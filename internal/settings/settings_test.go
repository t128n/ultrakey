package settings

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/t128n/ultrakey/internal/engine"
)

func TestLoadDefaultsWhenMissing(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "config"))
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Default()
	if got != want {
		t.Fatalf("Load = %+v, want %+v", got, want)
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Ultrakey")
	store := NewStore(dir)
	want := Settings{TapAction: engine.TapCapsLock, Enabled: false}
	if err := store.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got != want {
		t.Fatalf("Load = %+v, want %+v", got, want)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".settings-") {
			t.Fatalf("leftover temp file %s", entry.Name())
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(store.Path())
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("settings perm = %o, want 600", perm)
		}
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Fatalf("dir perm = %o, want 700", perm)
		}
	}
}

func TestSaveOverwritesAtomically(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "config"))
	first := Settings{TapAction: engine.TapEscape, Enabled: true}
	second := Settings{TapAction: engine.TapCapsLock, Enabled: false}
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(second); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got != second {
		t.Fatalf("Load = %+v, want %+v", got, second)
	}
}

func TestLoadRejectsMalformedAndUnknown(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cases := []string{
		`{"tap_action":`,
		`{"tap_action":"hyper"}`,
		`{"tap_action":12}`,
	}
	for _, body := range cases {
		if err := os.WriteFile(store.Path(), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); err == nil {
			t.Fatalf("Load(%q) succeeded, want error", body)
		}
	}
}

func TestLoadPreservesDefaultsForMissingFields(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	if err := os.WriteFile(store.Path(), []byte(`{"tap_action":"escape"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.TapAction != engine.TapEscape || !got.Enabled {
		t.Fatalf("Load = %+v, want escape enabled", got)
	}
}

func TestSaveRejectsInvalidTapAction(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Save(Settings{TapAction: engine.TapAction(99), Enabled: true}); err == nil {
		t.Fatal("Save accepted invalid TapAction")
	}
}

func TestParseTapAction(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want engine.TapAction
		ok   bool
	}{
		{"escape", engine.TapEscape, true},
		{"Escape", engine.TapEscape, true},
		{"capslock", engine.TapCapsLock, true},
		{"caps-lock", engine.TapCapsLock, true},
		{"nope", 0, false},
	} {
		got, err := ParseTapAction(tc.in)
		if (err == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Fatalf("ParseTapAction(%q) = (%v, %v)", tc.in, got, err)
		}
	}
}
