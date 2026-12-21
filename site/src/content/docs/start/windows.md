---
title: Windows setup
description: No permissions, no driver, no elevation. What Ultrakey can and can't reach on Windows.
---

Windows needs no permission, driver or administrator rights. Run Ultrakey and
it starts remapping.

## The Windows chord

Caps Lock + a key sends **Ctrl + Alt + Shift + key**. The Windows key is left
out on purpose: Ctrl + Alt + Shift + Win is the Office key, and pressing it
opens Office. Ultrakey doesn't change the registry to work around that.

## Where it doesn't work

Ultrakey uses a standard low-level keyboard hook, which Windows keeps away
from more privileged windows:

- Apps running as administrator, when Ultrakey isn't.
- The UAC prompt and the sign-in or lock screen.

In those places your keyboard works normally; you just don't get the chord.

## Sleep, lock and sign-out

When the PC sleeps or locks, Ultrakey releases any modifiers it holds. After
you wake or unlock it, it resumes once no keys are held. A manual Pause stays
paused.

## Launch at login

Check **Launch at login** in the menu, or run `ultrakey login on`. This adds
a per-user entry named `Ultrakey` under
`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`.
