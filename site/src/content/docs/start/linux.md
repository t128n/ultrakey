---
title: Linux setup
description: Give Ultrakey access to one keyboard and /dev/uinput, on Wayland or X11.
---

On Linux, Ultrakey grabs one physical keyboard and re-emits its keys through a
virtual keyboard named **Ultrakey Virtual Keyboard**. This sits below the
display server, so Wayland and X11 behave the same.

It needs read and write access to two device files:

- the keyboard's `/dev/input/eventN` node, and
- `/dev/uinput`, with the `uinput` kernel module available.

Ultrakey never changes device permissions itself. Grant them explicitly.

## Grant access for this session

1. Find your keyboard:

   ```sh
   ls -l /dev/input/by-id/
   ```

2. Give your user temporary access to that node and to uinput. The access
   lasts until reboot:

   ```sh
   sudo setfacl -m u:$USER:rw /dev/input/eventN /dev/uinput
   ```

3. Start Ultrakey on that keyboard:

   ```sh
   ultrakey --device /dev/input/eventN
   ```

   Or set `ULTRAKEY_DEVICE`. Without either, Ultrakey picks the first device
   that looks like a full keyboard: letters, Space, Enter and Shift, and no
   pointer.

:::caution
Don't make input devices world-readable and don't add yourself to the `input`
group. Both let any program read every keystroke.
:::

The repository ships `packaging/linux/99-ultrakey-input.rules.example`, a
udev rule that grants the active seat access. It's a convenience for testing,
not a vetted install: `uinput` can inject arbitrary input.

## No tray icon?

The tray uses StatusNotifierItem over D-Bus, which KDE, XFCE, sway and
AppIndicator setups show. Without a tray host, or with `--no-tray`, every menu
action is still available as a [command](/reference/cli/). Without `DISPLAY`
or `WAYLAND_DISPLAY`, Ultrakey runs headless automatically.

## Launch at login

`ultrakey login on` writes `~/.config/autostart/ultrakey.desktop`.
`ultrakey login off` removes it.

## Limits in this preview

- One keyboard at a time. A chord split across two keyboards doesn't work.
- If you restore while holding a key, release and press it again.
