---
title: Command line
description: Every ultrakey command, its output and exit codes.
---

Every menu action is also a command. Commands talk to the running instance
through a private folder in your config directory, with no network socket, so
they work without a visible tray.

```text
ultrakey [run] [--device PATH] [--no-tray]
ultrakey status
ultrakey pause | resume | restore
ultrakey tap escape|capslock
ultrakey login on|off|status
ultrakey debug [--json]
ultrakey version
```

## run

Starts Ultrakey. `run` is implied when you pass no command.

| Flag | Meaning |
| --- | --- |
| `--device PATH` | Linux: the keyboard's `/dev/input/eventN` node. Also read from `ULTRAKEY_DEVICE`. Ignored elsewhere. |
| `--no-tray` | Run without a menu. Use the commands below instead. |

## status

Prints the running instance's state:

```text
State: running
Tap action: Escape
Launch at login: off
Keyboard: /dev/input/event4
```

A `Message:` line appears when there is something to act on.
`Launch at login error:` appears when the system couldn't report the login
item. Exits with `1` when no instance is running.

## pause, resume, restore

- `pause` suspends remapping. Typing stays normal.
- `resume` starts it again, or retries setup after an error. It refuses while
  keys are held.
- `restore` hands the keyboard straight back to the system and starts paused
  next time. If Ultrakey isn't running, it says the keyboard is already native
  and exits with `0`.

See [Pause, restore and undo](/use/recovery/).

## tap

```sh
ultrakey tap escape     # default
ultrakey tap capslock
```

Sets what a tap on Caps Lock alone does. Works without a running instance: the
choice is saved for the next start.

## login

```sh
ultrakey login on
ultrakey login off
ultrakey login status
```

Turns launch at login on or off, or prints `Launch at login: on|off`. Works
without a running instance. It never grants permissions.

## debug

Prints internals: state, backend details, permissions, settings, paths. With
`--json`, a machine-readable snapshot. Works with or without a running
instance.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | The command failed; the reason is on stderr, prefixed `ultrakey:` |
| `2` | Unknown command or wrong arguments |
