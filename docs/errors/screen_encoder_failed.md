# Screen encoder failed
**Message:** `error: screen encoder failed: <DETAIL>`

## Description
The host cannot compress its screen to send it. `lightrdp host` stops: when it starts (Windows, `no H.264 encoder`), or during a session, and the session ends on both computers.

## Cause
`<DETAIL>` says what failed:
- `no H.264 encoder` (Windows): Windows has no H.264 encoder, for example on Windows "N" and "KN" editions without the Media Feature Pack.
- `cannot start the H.264 encoder`: the encoder (OpenH264 on Linux, Media Foundation on Windows) could not start, for example because it is missing or damaged.
- `cannot encode the picture`: the encoder failed while compressing a picture.
- `unsupported picture size` or `invalid frame`: the screen has a size the encoder cannot handle.

## Possible solution
- On Windows "N" and "KN" editions, install the Media Feature Pack (Settings > Apps > Optional features > Add a feature).
- On Linux, install or reinstall OpenH264: `sudo pacman -S openh264` (Arch Linux), `sudo apt install libopenh264-7` (Debian, Ubuntu) or `sudo dnf install openh264` (Fedora).
- Start the host again.

_Documented on: 2026-12-12 (updated 2026-12-20)_
