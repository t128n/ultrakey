---
title: Files and settings
description: Where Ultrakey keeps its settings and control folder on each platform.
---

Ultrakey keeps everything in one folder under your user config directory.
There is no settings window; the menu and the commands change this file for
you.

| Platform | Folder |
| --- | --- |
| macOS | `~/Library/Application Support/Ultrakey` |
| Windows | `%AppData%\Ultrakey` |
| Linux | `$XDG_CONFIG_HOME/Ultrakey`, usually `~/.config/Ultrakey` |

## settings.json

```json
{
  "tap_action": "escape",
  "enabled": true
}
```

| Key | Values | Set by |
| --- | --- | --- |
| `tap_action` | `escape`, `capslock` | **Tap action**, `ultrakey tap` |
| `enabled` | `true`, `false` | **Pause**/**Resume**, `ultrakey pause`/`resume`/`restore` |

Writes are atomic. A malformed file is reported as an error, not silently
reset, so you don't lose a setting by accident.

## Other files

| Path | Purpose |
| --- | --- |
| `instance.lock` | Keeps a second copy from starting. |
| `control/` | Private folder (mode `0700`) that the commands use to reach the running instance. |

## Launch at login

The login item lives where your system expects it, not in this folder:

| Platform | Location |
| --- | --- |
| macOS | **System Settings › General › Login Items** (SMAppService) |
| Windows | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value `Ultrakey` |
| Linux | `~/.config/autostart/ultrakey.desktop` |
