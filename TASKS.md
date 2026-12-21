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

# Docs site (`site/`)

- [x] Astro Starlight + React + shadcn/ui (base-nova, neutral) with the
      t128n registry theme; docs are the landing page
- [x] Map Starlight `--sl-*` variables onto t128n tokens, both themes
- [x] Chord demo island (shadcn Tabs, Kbd, Card): platform auto-detect,
      live key capture, aria-live summary
- [x] Pages: Overview, Install, macOS/Windows/Linux setup, Chords and taps,
      Tray menu, Pause/restore/undo, Troubleshooting, CLI, Files, Privacy
- [x] Fix stale `docs/linux.md` paths and `input` group advice in Linux
      backend error messages (contradicted the platform docs)
- [ ] Hosting: pick a host and set `site` in `astro.config.mjs` (enables
      sitemap and canonical URLs)
- [ ] CI job for `site` (`mise run check` in `site/`)

# Landing page (splash)

- [x] `/` uses Starlight's splash template with a Hero override (shadcn
      buttons instead of Starlight's pill LinkButton)
- [x] Hero screenshot, chord demo, 12-item feature grid (each links to its
      docs page), screenshot gallery (shadcn Tabs), get-started cards
- [x] Tray previews cropped in CSS (`TrayShot.astro`), no new image files
- [x] Mobile: no horizontal overflow at 390px (measured)
