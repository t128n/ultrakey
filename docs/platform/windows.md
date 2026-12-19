# Windows backend (preview, hardware-unverified)

Implemented in `internal/backend/windows/` using native Go and
`golang.org/x/sys/windows`; no driver, kernel extension, elevation, UIAccess,
or secure-desktop forwarding.

## Architecture

- `Start` launches a dedicated goroutine locked to one OS thread. That thread
  creates a hidden top-level message window, installs a `WH_KEYBOARD_LL` hook,
  and pumps Win32 messages.
- All engine calls, physical-state tracking, and `SendInput` calls happen on
  the hooked thread. The low-level hook callback runs there; control commands
  (Pause/Resume/Restore/SetTapAction/Close), power broadcasts, and session
  notifications are serialized onto the same thread through the window message
  queue. No lock is held across `SendInput`.
- Engine config: Caps Lock `VK_CAPITAL` (0x14); chord Ctrl+Alt+Shift using
  `VK_LCONTROL`/`VK_LMENU`/`VK_LSHIFT`; tap Escape `VK_ESCAPE` or Caps Lock.
  Win/Super is intentionally omitted from the Windows chord to avoid the
  documented full four-modifier Office Key shortcut; there is no registry
  workaround or alternate profile.
- Hook callback observes `WM_KEYDOWN/WM_SYSKEYDOWN` and
  `WM_KEYUP/WM_SYSKEYUP`:
  - Events carrying this process's `dwExtraInfo` tag are `OwnOutput` and pass
    through `CallNextHookEx` untouched.
  - Other `LLKHF_INJECTED` events are `Synthetic` and also bypass the engine
    and pass through untouched; Ultrakey's own output is distinguished from all
    injected input by the process-specific tag.
  - Hardware events update physical modifier/repeat tracking and are fed to the
    engine even while suspended so releases and neutral checks stay accurate.
- Physical modifier state is derived from observed hardware edges (left/right
  Ctrl/Alt/Shift/Win), not `GetAsyncKeyState`; it starts neutral at hook
  installation and does not replay keys already held before that moment.
- `--device`/`Options.Device` is ignored on Windows: the low-level hook observes
  all keyboards in the desktop session.
- Decisions: `Pass` forwards via `CallNextHookEx`; `Consume` suppresses the
  event; `Replace` sends each synthetic output individually through
  `SendInput` with the process `dwExtraInfo` tag (preserving result checks),
  then forwards the original event via `CallNextHookEx` when `Forward` is
  present so native scan codes/identity are preserved.
- Partial injection failure: the backend calls `engine.OutputFailed` with the
  count actually applied, injects cleanup outputs best-effort, suppresses the
  original event, and enters `StateError` with an actionable message while
  the engine is suspended. Ordinary input continues to pass.
- Power/session: the hidden window handles `WM_POWERBROADCAST`
  suspend/resume and, where `WTSRegisterSessionNotification` succeeds,
  `WM_WTSSESSION_CHANGE` lock/unlock/logoff. Suspend or lock resets the engine
  and releases owned synthetic modifiers. If remapping was running before
  suspend/lock, resume/unlock automatically resumes once no key or modifier is
  physically held (releases are observed while suspended). Manual pauses and
  error states are not auto-resumed. `WM_QUERYENDSESSION`/`WM_ENDSESSION`
  release owned modifiers and stop the loop.

## Permissions and failure modes

Windows needs no accessibility-style permission, installer, driver, or
elevation for ordinary desktop apps. The low-level hook and `SendInput` obey
Windows integrity/UIPI boundaries:

- Elevated windows, UAC/secure desktop, and secure input paths are not
  intercepted or bypassed; hook behavior across integrity levels is a known
  platform limitation and must be documented in hardware validation.
- If `SetWindowsHookEx` fails or `SendInput` fails, the error is actionable and
  visible in the tray/CLI; retry is available after the cause is resolved.
- A hard kill that cannot run cleanup may leave synthetic modifiers logically
  down; Windows message-loop/session shutdown paths release owned modifiers.
  Forced-exit recovery must be verified on real hardware before advertising
  the backend as release-ready.

## Launch at login and undo

- Per-user `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` value
  `Ultrakey` = quoted executable path. Off by default; read from the registry
  for checkbox/status state.
- Undo: uncheck Launch at login, `ultrakey login off`, or remove that Run
  value. Quit removes the hook and releases owned modifiers.
- Settings: `%AppData%\Ultrakey\settings.json` (tap action and enabled state),
  written atomically.
- Packaging: `dist\ultrakey.exe`, zip, and `packaging/windows/installer.iss`
  (per-user Inno Setup; `PrivilegesRequired=lowest`).

## Hardware validation still required

Windows 11 x64 on the native host: two real apps binding Caps+letter;
German AltGr `@`; Office not launching; repeats; both release orders; physical
modifier overlap; Pause mid-chord; sleep/wake; logout; forced quit; blocked
injection; denied/incomplete injection cleanup; IME behavior; Alt-alone menu
activation; competing remapper; Caps Lock tap text case and lock
state/checkbox LED. See `docs/validation.md`.

Files: `adapter.go`, `hook.go`, `winapi.go`, `state.go`, `doc.go`,
`state_test.go`.
