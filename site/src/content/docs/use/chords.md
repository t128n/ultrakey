---
title: Chords and taps
description: What each platform sends when you hold or tap Caps Lock, and how to bind the chord in apps.
---

Ultrakey turns Caps Lock into one key with two jobs: hold it for a chord, tap
it for Escape.

## Hold for a chord

While you hold Caps Lock, every key you press reaches the focused app with the
chord's modifiers held:

| Platform | Caps Lock + K sends |
| --- | --- |
| macOS | <kbd>⌃</kbd> <kbd>⌥</kbd> <kbd>⇧</kbd> <kbd>⌘</kbd> <kbd>K</kbd> (Control, Option, Shift, Command) |
| Windows | <kbd>Ctrl</kbd> <kbd>Alt</kbd> <kbd>Shift</kbd> <kbd>K</kbd> |
| Linux | <kbd>Ctrl</kbd> <kbd>Alt</kbd> <kbd>Shift</kbd> <kbd>Super</kbd> <kbd>K</kbd> |

Windows leaves out the Windows key, because Ctrl + Alt + Shift + Win opens
Office. See [Windows setup](/start/windows/).

Ultrakey stores no shortcuts and launches nothing. The chord is just keys:
bind it wherever an app or the system lets you record a shortcut, the same way
you'd type it by hand.

Release Caps Lock and the other key in either order: Ultrakey lets go of
every modifier it added, so nothing stays stuck.

## Tap for Escape

Press and release Caps Lock without pressing another key, and Ultrakey sends
<kbd>Esc</kbd> on release.

Prefer the original key? Choose **Tap action › Caps Lock** in the menu, or
run:

```sh
ultrakey tap capslock
```

A tap then toggles Caps Lock as usual. Holding it for a chord never turns Caps
Lock on. Switch back with `ultrakey tap escape`.
