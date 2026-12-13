# Screen capture unavailable
**Message:** `error: screen capture unavailable: <DETAIL>`

## Description
The host cannot capture its screen. `lightrdp host` stops: when `lightrdp host` starts, or during a session, after both people confirmed the safety code.

## Cause
`<DETAIL>` says what failed:
- `no graphical session`: the host runs without a desktop, for example over SSH or as a service.
- `no session bus`, `the session bus closed`, `no screen capture portal` or `cannot reach the screen capture portal`: the screen capture portal (`xdg-desktop-portal`) is not installed, not running, or stopped.
- `the screen capture portal cannot share monitors`: the portal of your desktop cannot capture a monitor.
- `screen sharing was cancelled` or `no screen was selected`: the person at the host closed the screen picker without choosing a screen.
- `screen capture portal CreateSession failed`, `screen capture portal SelectSources failed`, `screen capture portal Start failed`, `the screen capture portal refused the request`, `the screen capture portal returned no session` or `unexpected screen capture portal response`: the portal of your desktop could not start a screen capture.
- `cannot open the screen stream`, `cannot start the screen stream`, `the screen stream connection failed`, `the screen stream failed`, `the screen stream stopped`, `unsupported screen format` or `no picture from the screen stream`: PipeWire could not send the picture or stopped it, for example because sharing was stopped from the desktop.
- `unsupported picture size`: the screen is larger than 7680 x 4320 pixels.
- `not supported on this system`: screen sharing only works on Linux for now.

## Possible solution
- Run `lightrdp host` in a desktop session, not over SSH.
- Install PipeWire, `xdg-desktop-portal` and the portal for your desktop (for example `xdg-desktop-portal-hyprland`, `xdg-desktop-portal-gnome` or `xdg-desktop-portal-kde`), then log out and in again.
- Choose a screen in the picker that appears after both people answer `y`.
- See [Screen sharing](../app/screen/README.md#requirements).

_Documented on: 2026-12-12_
