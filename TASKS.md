# UI/UX craft pass — checklist

Surfaces: native tray menu (`internal/desktop/tray.go`), macOS permission
wizard (`permission_wizard_darwin.m`), CLI copy (`cmd/ultrakey`), headless
previews (`docs/ui/*.html`, `docs/screenshots/`).

- [x] Audit surfaces, tokens (preview CSS vars), build/test setup (`mise run check`)
- [x] Tray status row: short headline + wrapped detail rows instead of one
      unbounded, non-wrapping native menu title (errors made menus ~900px wide)
- [x] Keep state visible when a message is present (was: message replaced
      `Running`/`Paused` entirely)
- [x] Tray icon tooltip reflects state (`Ultrakey — Paused`), not static
- [x] Unit tests for the status layout function
- [x] Preview HTML mirrors native menus: no wrapping, no monospace debug rows
- [x] Regenerate tray screenshots headlessly (only error + debug: the rest are
      unchanged and were rendered on macOS with SF Pro, which Linux lacks)
- [x] Update `docs/ui.md` menu contract

## Not done / follow-ups

- [ ] Paused/error state in the tray icon itself (needs new template icon assets)
- [ ] macOS wizard: brief "access granted" confirmation before it closes
      (Objective-C; needs a macOS host to verify visually)
- [ ] Native capture of the new status rows on macOS, Windows and Linux hosts
