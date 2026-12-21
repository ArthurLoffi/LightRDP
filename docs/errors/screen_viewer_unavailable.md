# Screen viewer unavailable
**Message:** `error: screen viewer unavailable: <DETAIL>`

## Description
The client cannot show the host's screen. `lightrdp join` stops: when it starts, or during a session, after both people confirmed the safety code.

## Cause
`<DETAIL>` says what failed:
- `no graphical session` (Linux) or `no interactive desktop` (Windows): the client runs without a desktop, for example over SSH or as a service.
- `cannot open a window`: the desktop refused to open the window.
- `no H.264 decoder` (Windows): Windows has no H.264 decoder, for example on Windows "N" and "KN" editions without the Media Feature Pack.
- `cannot start the H.264 decoder`: the decoder (OpenH264 on Linux, Media Foundation on Windows) could not start.
- `cannot decode the picture` (Windows): the decoder returned a picture it cannot show.
- `unsupported picture size`: the host sent a picture larger than 7680 x 4320 pixels.
- `not supported on this system`: showing the screen only works on Linux and on 64-bit Windows.

## Possible solution
- Run `lightrdp join` in a desktop session, not over SSH.
- On Windows "N" and "KN" editions, install the Media Feature Pack (Settings > Apps > Optional features > Add a feature).
- On Linux, install OpenH264: `sudo pacman -S openh264` (Arch Linux), `sudo apt install libopenh264-7` (Debian, Ubuntu) or `sudo dnf install openh264` (Fedora).
- See [Screen sharing](../app/screen/README.md#requirements).

_Documented on: 2026-12-12 (updated 2026-12-20)_
