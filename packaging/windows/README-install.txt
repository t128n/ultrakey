Ultrakey (Windows preview build)
================================

Run ultrakey.exe. It starts in the notification area and requests no elevation.

Setup
-----
- Bind shortcuts in other apps using Ctrl+Alt+Shift (hold Caps Lock and press
  the shortcut key). The Windows key is intentionally not part of the chord.
- Press and release Caps Lock alone to send Escape.
- Right-click the tray icon for Pause/Resume, Tap action, Launch at login, Quit.
- Launch at login is off by default. It is stored in the current user's
  HKCU\Software\Microsoft\Windows\CurrentVersion\Run value "Ultrakey".
- Settings live in %AppData%\Ultrakey\settings.json.

Undo
----
- Click the tray icon, then Quit. The low-level hook is removed and any
  modifiers Ultrakey added are released.
- To remove launch at login, uncheck Launch at login, run
  `ultrakey.exe login off`, or delete the HKCU Run value "Ultrakey".
- Uninstall via Settings > Apps > Ultrakey, or delete the folder.

Status commands
---------------
  ultrakey.exe status
  ultrakey.exe pause
  ultrakey.exe resume
  ultrakey.exe restore
  ultrakey.exe login on|off|status

This build has not been hardware-validated on Windows 11. See the project
documentation before using it as a daily driver.
