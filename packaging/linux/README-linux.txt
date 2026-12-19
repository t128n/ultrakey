Ultrakey (Linux preview build)
==============================

Requirements
------------
- evdev input device access for one selected physical keyboard.
- /dev/uinput write access to create the virtual keyboard.
- A StatusNotifierItem tray host (most KDE/XFCE/sway/AppIndicator setups) or
  the local CLI commands below when no tray is visible.

Development setup (explicit authorized test device)
---------------------------------------------------
1. Confirm the selected keyboard path:
     ls -l /dev/input/by-id/
2. Grant the active user temporary ACL access to that one event node and
   uinput (paths vary):
     sudo setfacl -m u:$USER:rw /dev/input/eventN /dev/uinput
3. Run: ultrakey --device /dev/input/eventN
   or set ULTRAKEY_DEVICE.

Do not chmod input nodes world-readable and do not add your user to a broad
input group. See packaging/linux/99-ultrakey-input.rules.example for an
active-session uaccess example; it is not a validated least-privilege install.

Local control (works without a visible tray)
--------------------------------------------
  ultrakey status
  ultrakey pause
  ultrakey resume
  ultrakey restore
  ultrakey tap escape|capslock
  ultrakey login on|off|status

Behavior
--------
- Hold Caps Lock + a key for Ctrl+Alt+Shift+Super plus that key.
- Tap Caps Lock alone for Escape by default, or choose Caps Lock in Tap action.
- Launch at login uses the XDG autostart entry
  $XDG_CONFIG_HOME/autostart/ultrakey.desktop (off by default).
- Settings live in $XDG_CONFIG_HOME/Ultrakey/settings.json.

Undo / recovery
---------------
- `ultrakey restore` releases Ultrakey's modifiers, ungrabs the selected
  keyboard, and closes the virtual keyboard immediately. The physical keyboard
  returns to native operation.
- `ultrakey pause` keeps ordinary keyboard input flowing through the virtual
  device while remapping is suspended.
- Quit from the tray or send SIGINT/SIGTERM to ungrab and remove the virtual
  keyboard.
- Remove the autostart file with `ultrakey login off`.
- Remove temporary device access with `sudo setfacl -x u:$USER
  /dev/input/eventN /dev/uinput` (device paths may change across reboots);
  a reboot also clears temporary ACLs. If you installed
  `/etc/udev/rules.d/99-ultrakey-input.rules`, delete it and reload udev rules
  and trigger devices.

This build has not been hardware-validated on Wayland or X11. See the project
documentation before using it as a daily driver.
