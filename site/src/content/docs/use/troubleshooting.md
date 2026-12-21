---
title: Troubleshooting
description: What Ultrakey's status messages mean and what to do about them.
---

Start with:

```sh
ultrakey status
```

It prints the state and the full message the menu shortens. Each section below
starts with the headline you see in the menu.

## Ultrakey is not running

`ultrakey status` reports `Ultrakey is not running` when no instance answers.
Start it from your app launcher, or with `mise run dev` from a source
checkout. Only one instance runs at a time; a second start prints
`Ultrakey is already running.`

## Accessibility permission required

macOS hasn't granted access yet. Follow the setup window, or see
[macOS setup](/start/macos/). Remapping starts by itself once access is
granted.

## Could not start the keyboard event tap

Accessibility is granted, but macOS still refused the event tap. Grant
**Input Monitoring** too, in **System Settings › Privacy & Security**. Ultrakey
opens that pane for you.

## Cannot resume

A key or modifier was still held when you chose **Resume**. Let go of every
key and choose **Resume** again.

## Event tap disabled by macOS

macOS turns event taps off when they respond too slowly or after certain user
input. Ultrakey resets, pauses, and after a timeout resumes on its own once
no keys are held. Otherwise choose **Resume**.

## Permission denied opening /dev/…

Linux: your user can't open the keyboard node or `/dev/uinput`. See
[Linux setup](/start/linux/).

## No usable physical keyboard found

Linux: no device looked like a full keyboard, or the one you named isn't one.
Check `ls -l /dev/input/by-id/` and pass the right node with `--device`.

## Keyboard disconnected

Linux: the keyboard went away while grabbed. Ultrakey released it and removed
the virtual keyboard. Reconnect it and choose **Retry**, or restart Ultrakey.

## Launch at login doesn't stick

On macOS, approve Ultrakey in **System Settings › General › Login Items**.
`ultrakey login status` shows what the system reports.

## Still stuck

Run `ultrakey debug` (or `ultrakey debug --json`) and include the output in
an [issue](https://github.com/t128n/ultrakey/issues). It contains state, paths
and permission flags, never keystrokes.
