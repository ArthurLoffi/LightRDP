# Screen viewer unavailable
**Message:** `error: screen viewer unavailable: <DETAIL>`

## Description
The client cannot show the host's screen. `lightrdp join` stops: when it starts, or during a session, after both people confirmed the safety code.

## Cause
`<DETAIL>` says what failed:
- `no graphical session`: the client runs without a desktop, for example over SSH.
- `cannot open a window`: the desktop refused to open the window.
- `cannot start the H.264 decoder`: the OpenH264 library could not start.
- `unsupported picture size`: the host sent a picture larger than 7680 x 4320 pixels.
- `not supported on this system`: showing the screen only works on Linux for now.

## Possible solution
- Run `lightrdp join` in a desktop session, not over SSH.
- Install OpenH264: `sudo pacman -S openh264` (Arch Linux), `sudo apt install libopenh264-7` (Debian, Ubuntu) or `sudo dnf install openh264` (Fedora).
- See [Screen sharing](../app/screen/README.md#requirements).

_Documented on: 2026-12-12_
