# Screen sharing
See the host's screen live on the client during a session.

## Starting
Screen sharing starts at the same moment as the [Chat](../chat/README.md): after the two computers connect and both people confirm the safety code with `y`. On the host, the question names the screen:
```
Accept "<YOUR_ID>" and share your screen with this code? [y/N]
```
Answer `y` only if the code is the same and you want that person to see your screen. Nothing is shown on the client before both people answer `y`. Both answers must arrive within 60 seconds of the request; if the client confirms later, the host refuses the request and shares nothing.

After both answers, the host's system asks which screen to share (on Hyprland, GNOME, KDE and other Wayland desktops, a window to pick a monitor). Then the host shows:
```
 DataChannel 'chat' open! Type messages:
Sharing your screen with "<YOUR_ID>".
```
The client opens a window called `LightRDP - <HOST_ID>` with the host's screen, and shows:
```
 DataChannel 'chat' open! Type messages:
Showing the screen of "<HOST_ID>".
```
The chat keeps working in the terminal on both computers.

## Ending
Screen sharing and the chat are one session: stopping one stops the other.
- Press `Ctrl+C` in the terminal of the host or the client, or close the window on the client.
- If the host cancels the screen picker, or the screen can no longer be captured or shown, the session ends with an error. See [Errors](#errors).

When one computer ends the session, the other one shows `Session ended by the other computer.` and stops too. The computer that was sharing or showing the screen prints:
```
Screen sharing stopped.
```

## Requirements
For now, screen sharing works on Linux only.
- **Host:** a Wayland desktop session with the screen capture portal (`xdg-desktop-portal` and the portal for your desktop, for example `xdg-desktop-portal-hyprland`, `xdg-desktop-portal-gnome` or `xdg-desktop-portal-kde`), PipeWire and the OpenH264 library. `lightrdp host` refuses to start without them, for example over SSH.
- **Client:** a desktop session (Wayland or X11) and the OpenH264 library. `lightrdp join` refuses to start without a desktop session.
- On Windows, LightRDP only opens the chat: the host does not share its screen, and the client does not show one.

Install the libraries on Linux:

| System | Command |
|---|---|
| Arch Linux | `sudo pacman -S openh264 pipewire xdg-desktop-portal` |
| Debian, Ubuntu | `sudo apt install libopenh264-7 libpipewire-0.3-0t64 xdg-desktop-portal` |
| Fedora | `sudo dnf install openh264 pipewire-libs xdg-desktop-portal` |

## Things to know
- The picture goes straight from one computer to the other, encrypted, like the chat. It never passes through the server.
- One screen is shared: the one picked in the system window. To share another one, start a new session.
- The picture is sent at up to 30 frames per second and about 2 Mbit/s. On a slow network it can look blurry for a moment. After a network problem, the picture recovers by itself within a second or two.
- The screen is never saved to a file or written to a log by LightRDP.
- A host or client from an older version connects without screen sharing: only the chat opens.
- The client can only watch. Controlling the mouse and keyboard is not available yet.
