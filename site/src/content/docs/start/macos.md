---
title: macOS setup
description: Grant Accessibility access with the drag-and-drop setup window, and turn on launch at login.
---

Ultrakey needs **Accessibility** access to see and change keyboard events. On
some macOS versions it also needs **Input Monitoring**.

## Grant access

When access is missing, Ultrakey opens the matching System Settings pane and
a small floating window with its app icon.

1. Drag the Ultrakey icon from the window into the list in System Settings.
2. Switch Ultrakey on.

That's it. Ultrakey checks every 250 ms and starts remapping as soon as macOS
grants access; you don't need to press Retry. If you closed the window, choose
**Retry** in the menu or run `ultrakey resume` to reopen it.

To grant access by hand: **System Settings › Privacy & Security ›
Accessibility**, then switch Ultrakey on.

:::note
The setup window only appears when Ultrakey runs with its menu bar icon.
With `--no-tray` it reports the error in `ultrakey status` instead.
:::

## Rebuilt from source?

Access is tied to the app's signed identity. Development builds use the
stable identifier `dev.ultrakey.preview`, so rebuilding keeps the grant. If an
older build is still in the list and access doesn't take, remove it with
**−** and add Ultrakey again.

## Launch at login

Check **Launch at login** in the menu, or run `ultrakey login on`. It needs
macOS 13 or later and uses the system's login items. If macOS asks for
approval, approve Ultrakey in **System Settings › General › Login Items**.

## How it works

macOS latches Caps Lock below every event tap, so suppressing the key alone
can't stop the light or the latch. While active, Ultrakey asks the keyboard
driver to report Caps Lock as F19, swallows F19 in an event tap, and adds the
chord's modifier flags to the next key. Pause, Restore and Quit remove that
mapping again. Tapping Caps Lock alone with **Tap action › Caps Lock** toggles
the real Caps Lock state and light.
