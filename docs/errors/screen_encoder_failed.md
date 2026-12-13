# Screen encoder failed
**Message:** `error: screen encoder failed: <DETAIL>`

## Description
The host captured its screen but could not compress it to send it. The session ends on both computers.

## Cause
`<DETAIL>` says what failed:
- `cannot start the H.264 encoder`: the OpenH264 library could not start, for example because it is missing or damaged.
- `cannot encode the picture`: OpenH264 failed while compressing a picture.
- `unsupported picture size` or `invalid frame`: the screen has a size the encoder cannot handle.

## Possible solution
- Install or reinstall OpenH264: `sudo pacman -S openh264` (Arch Linux), `sudo apt install libopenh264-7` (Debian, Ubuntu) or `sudo dnf install openh264` (Fedora).
- Start the host again.

_Documented on: 2026-12-12_
