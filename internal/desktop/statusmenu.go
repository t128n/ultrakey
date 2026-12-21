package desktop

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Native menu rows never wrap: a long title widens the whole menu instead.
// The tray therefore shows a short headline plus a few pre-wrapped detail
// rows, and keeps the complete message in the row tooltips and in
// `ultrakey status`.
const (
	statusWrapWidth     = 44
	maxStatusDetailRows = 3
)

// statusLayout is the tray's status block for one StatusView.
type statusLayout struct {
	// Headline is the first, disabled menu row.
	Headline string
	// Detail holds at most maxStatusDetailRows wrapped rows.
	Detail []string
	// Message is the complete, unwrapped message ("" when none).
	Message string
	// IconTooltip labels the tray/menu bar icon itself.
	IconTooltip string
}

func layoutStatus(view StatusView) statusLayout {
	base := stateTitle(view.State)
	msg := strings.TrimSpace(view.Message)
	out := statusLayout{Headline: base, Message: msg}
	if msg != "" {
		rest := msg
		if view.State == "error" {
			if head, tail, ok := splitHeadline(msg); ok {
				out.Headline = head
				rest = tail
			}
		}
		if !strings.EqualFold(strings.TrimRight(rest, "."), out.Headline) {
			out.Detail = wrapRows(capitalize(rest), statusWrapWidth, maxStatusDetailRows)
		}
	}
	out.IconTooltip = "Ultrakey — " + out.Headline
	return out
}

func stateTitle(state string) string {
	switch state {
	case "running":
		return "Running"
	case "paused":
		return "Paused"
	case "error":
		return "Setup required"
	default:
		return "Stopped"
	}
}

// splitHeadline takes a short leading clause ("Accessibility permission
// required: drag Ultrakey …") as the headline. Single-word prefixes such as a
// Go error's "settings:" package tag are not treated as headlines.
func splitHeadline(msg string) (head, rest string, ok bool) {
	trimmed := strings.TrimRight(msg, ".")
	if utf8.RuneCountInString(trimmed) <= statusWrapWidth && strings.Contains(trimmed, " ") &&
		!strings.ContainsAny(trimmed, ":;") && !strings.Contains(trimmed, ". ") {
		return capitalize(trimmed), "", true
	}
	cut := -1
	for _, sep := range []string{": ", "; ", ". "} {
		if i := strings.Index(msg, sep); i > 0 && (cut < 0 || i < cut) {
			cut = i
		}
	}
	if cut < 0 {
		return "", "", false
	}
	head = msg[:cut]
	if utf8.RuneCountInString(head) > statusWrapWidth || !strings.Contains(head, " ") {
		return "", "", false
	}
	return capitalize(head), strings.TrimSpace(msg[cut+2:]), true
}

// wrapRows word-wraps s into rows of at most width runes. Words longer than a
// row are split; text beyond maxRows ends the last row with an ellipsis.
func wrapRows(s string, width, maxRows int) []string {
	var rows []string
	var line []rune
	flush := func() {
		if len(line) > 0 {
			rows = append(rows, string(line))
			line = line[:0]
		}
	}
	for _, word := range strings.Fields(s) {
		w := []rune(word)
		for len(w) > width {
			flush()
			rows = append(rows, string(w[:width]))
			w = w[width:]
		}
		switch {
		case len(line) == 0:
			line = append(line, w...)
		case len(line)+1+len(w) <= width:
			line = append(line, ' ')
			line = append(line, w...)
		default:
			flush()
			line = append(line, w...)
		}
	}
	flush()
	if len(rows) <= maxRows {
		return rows
	}
	rows = rows[:maxRows]
	last := []rune(rows[maxRows-1])
	if len(last) > width-1 {
		last = last[:width-1]
	}
	rows[maxRows-1] = strings.TrimRightFunc(string(last), unicode.IsSpace) + "…"
	return rows
}

func capitalize(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError || unicode.IsUpper(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}
