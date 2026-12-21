---
title: Privacy and scope
description: What Ultrakey does with your keystrokes, and what it deliberately doesn't do.
---

Ultrakey sits between your keyboard and every app, so it's built to do as
little as possible.

## What it does with keys

Each key event passes through in memory, unchanged unless Caps Lock is held or
tapped. Nothing is written to disk, logged or sent anywhere. Ultrakey's own
synthetic keys carry a private tag so it never processes them twice.

## What it doesn't do

- No network access, telemetry or automatic updates.
- No key logs or typed-text capture. `ultrakey debug` reports state, never
  keys.
- No clipboard access.
- No macros, layers, app launcher, per-app bindings or shortcut editor.
- No driver, kernel extension, Electron or web view, and no administrator
  rights.

## What it stores

One settings file with two values, an instance lock and a private control
folder. See [Files and settings](/reference/files/).

## License

Ultrakey is open source under the MIT license.
[Read the source](https://github.com/t128n/ultrakey).
