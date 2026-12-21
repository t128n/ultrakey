package desktop

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLayoutStatus(t *testing.T) {
	tests := []struct {
		name     string
		view     StatusView
		headline string
		detail   []string
	}{
		{
			name:     "running",
			view:     StatusView{State: "running"},
			headline: "Running",
		},
		{
			name:     "paused keeps state with message below",
			view:     StatusView{State: "paused", Message: "Restored to native keyboard"},
			headline: "Paused",
			detail:   []string{"Restored to native keyboard"},
		},
		{
			name:     "message repeating the state is dropped",
			view:     StatusView{State: "stopped", Message: "Stopped"},
			headline: "Stopped",
		},
		{
			name: "macOS permission error",
			view: StatusView{State: "error", Message: "Accessibility permission required: drag Ultrakey into " +
				"System Settings > Privacy & Security > Accessibility and switch it on."},
			headline: "Accessibility permission required",
			detail: []string{
				"Drag Ultrakey into System Settings > Privacy",
				"& Security > Accessibility and switch it on.",
			},
		},
		{
			name:     "short error is its own headline",
			view:     StatusView{State: "error", Message: "Ultrakey is not running"},
			headline: "Ultrakey is not running",
		},
		{
			name:     "package-tag prefix is not a headline",
			view:     StatusView{State: "error", Message: "settings: unexpected end of JSON input"},
			headline: "Setup required",
			detail:   []string{"Settings: unexpected end of JSON input"},
		},
		{
			name: "long error is clipped with ellipsis",
			view: StatusView{State: "error", Message: "Ultrakey could not initialize its Windows key rules and " +
				"something else happened that is long. Restart Ultrakey; if the problem continues, report " +
				"this error with the full text from ultrakey status."},
			headline: "Setup required",
			detail: []string{
				"Ultrakey could not initialize its Windows",
				"key rules and something else happened that",
				"is long. Restart Ultrakey; if the problem…",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := layoutStatus(tt.view)
			if got.Headline != tt.headline {
				t.Fatalf("headline = %q, want %q", got.Headline, tt.headline)
			}
			if !reflect.DeepEqual(got.Detail, tt.detail) {
				t.Fatalf("detail = %q, want %q", got.Detail, tt.detail)
			}
			if got.IconTooltip != "Ultrakey — "+tt.headline {
				t.Fatalf("icon tooltip = %q", got.IconTooltip)
			}
			if got.Message != strings.TrimSpace(tt.view.Message) {
				t.Fatalf("message = %q, want full message", got.Message)
			}
			for _, row := range append([]string{got.Headline}, got.Detail...) {
				if n := utf8.RuneCountInString(row); n > statusWrapWidth {
					t.Fatalf("row %q is %d runes, max %d", row, n, statusWrapWidth)
				}
			}
		})
	}
}

func TestWrapRowsSplitsLongWords(t *testing.T) {
	got := wrapRows("open /dev/input/by-id/usb-Vendor_Keyboard-event-kbd now", 16, 5)
	want := []string{"open", "/dev/input/by-id", "/usb-Vendor_Keyb", "oard-event-kbd", "now"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wrapRows = %q, want %q", got, want)
	}
}
