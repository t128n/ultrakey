package desktop

import "strings"

func quoteWindowsRun(exe string) string {
	// Registry Run command lines are parsed by CreateProcess-like rules: a
	// quoted path handles spaces. Embedded quotes are stripped defensively.
	clean := strings.ReplaceAll(exe, `"`, "")
	return `"` + clean + `"`
}
