# Third-party notices

Ultrakey's original source is MIT-licensed (see `LICENSE`). Direct Go
dependencies were reviewed for license compatibility; no implementation code
was copied from projects with incompatible or unclear licenses.

| Module | Version | License | Use |
| --- | --- | --- | --- |
| `fyne.io/systray` | v1.12.2 | Apache-2.0 | Tray/menu bar abstraction and native backends |
| `github.com/godbus/dbus/v5` | v5.1.0 | BSD-2-Clause | D-Bus transport used by `fyne.io/systray` on Linux |
| `golang.org/x/sys` | v0.51.0 | BSD-3-Clause | Win32, `unix`, and registry syscall wrappers |

Full license texts are distributed by the upstream modules and are available
from the Go module cache (`go env GOMODCACHE`). Transitive dependencies of
these modules, if any, are listed by `go mod graph` and must be reviewed again
when dependencies are upgraded. The repository contains no borrowed remapper
implementation; architectural references in the problem statement informed
the design only.

Pre-release naming note: `dev.ultrakey.preview` is a provisional macOS bundle
identifier used for local builds. Confirm the public name and stable app IDs
before publishing or reserving them.
