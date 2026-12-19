package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/t128n/ultrakey/internal/desktop"
)

func TestVersionAndHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"version"}, &out, &errOut); code != 0 {
		t.Fatalf("version exit = %d, stderr=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "ultrakey") {
		t.Fatalf("version output = %q", out.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--help"}, &out, &errOut); code != 0 {
		t.Fatalf("help exit = %d", code)
	}
	for _, want := range []string{"ultrakey status", "ultrakey pause", "ultrakey tap", "ultrakey login"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help missing %q:\n%s", want, out.String())
		}
	}
}

func TestUnknownCommandAndBadArgs(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"nope"}, &out, &errOut); code != 2 {
		t.Fatalf("unknown command exit = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"tap"}, &out, &errOut); code != 2 {
		t.Fatalf("tap missing arg exit = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"tap", "bogus"}, &out, &errOut); code != 2 {
		t.Fatalf("tap bogus exit = %d, want 2", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"login"}, &out, &errOut); code != 2 {
		t.Fatalf("login missing arg exit = %d, want 2", code)
	}
}

func TestPrintStatusCopy(t *testing.T) {
	var buf bytes.Buffer
	printStatus(&buf, desktop.StatusView{
		State:     "running",
		TapAction: "escape",
		LoginItem: true,
		Device:    "/dev/input/event4",
	})
	got := buf.String()
	want := "State: running\nTap action: Escape\nLaunch at login: on\nKeyboard: /dev/input/event4\n"
	if got != want {
		t.Fatalf("printStatus:\n%s\nwant:\n%s", got, want)
	}
	buf.Reset()
	printStatus(&buf, desktop.StatusView{
		State:          "error",
		Message:        "Accessibility permission required",
		TapAction:      "capslock",
		LoginItemError: "login approval needed",
	})
	got = buf.String()
	if !strings.Contains(got, "Message: Accessibility permission required") ||
		!strings.Contains(got, "Tap action: Caps Lock") ||
		!strings.Contains(got, "Launch at login error: login approval needed") {
		t.Fatalf("unexpected error status output:\n%s", got)
	}
}
