# Screen sharing
See the host's screen live on the client during a session.

## Starting
Screen sharing starts at the same moment as the [Chat](../chat/README.md): after the two computers connect and both people confirm the safety code with `y`. On the host, the question names the screen:
```
Accept "<YOUR_ID>" and share your screen with this code? [y/N]
```
Answer `y` only if the code is the same and you want that person to see your screen. Nothing is shown on the client before both people answer `y`. Both answers must arrive within 60 seconds of the request; if the client confirms later, the host refuses the request and shares nothing.

After both answers, the host's system asks which screen to share: on Windows, the Windows screen picker; on Hyprland, GNOME, KDE and other Wayland desktops, a window to pick a monitor. Then the host shows:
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
- If the host closes or cancels the screen picker, or the screen can no longer be captured or shown, the session ends with an error. See [Errors](#errors).

When one computer ends the session, the other one shows `Session ended by the other computer.` and stops too. The computer that was sharing or showing the screen prints:
```
Screen sharing stopped.
```

## Requirements
Screen sharing works on Linux and on Windows (64-bit), in any mix: a Windows host with a Linux client, and the other way around.

### Windows
- **Host and client:** Windows 10 version 1903 or later, run from a signed-in desktop, not as a service or over SSH. Remote Desktop sessions work too. `lightrdp host` and `lightrdp join` refuse to start without a desktop.
- Windows "N" and "KN" editions need the **Media Feature Pack** (Settings > Apps > Optional features > Add a feature > Media Feature Pack). Without it, `lightrdp host` and `lightrdp join` refuse to start with `screen encoder failed: no H.264 encoder` or `screen viewer unavailable: no H.264 decoder`.
- Nothing else to install: Windows already includes what LightRDP uses.

### Linux
- **Host:** a Wayland desktop session with the screen capture portal (`xdg-desktop-portal` and the portal for your desktop, for example `xdg-desktop-portal-hyprland`, `xdg-desktop-portal-gnome` or `xdg-desktop-portal-kde`), PipeWire and the OpenH264 library. `lightrdp host` refuses to start without them, for example over SSH.
- **Client:** a desktop session (Wayland or X11) and the OpenH264 library. `lightrdp join` refuses to start without a desktop session.

Install the libraries on Linux:

| System | Command |
|---|---|
| Arch Linux | `sudo pacman -S openh264 pipewire xdg-desktop-portal` |
| Debian, Ubuntu | `sudo apt install libopenh264-7 libpipewire-0.3-0t64 xdg-desktop-portal` |
| Fedora | `sudo dnf install openh264 pipewire-libs xdg-desktop-portal` |

## Things to know
- The picture goes straight from one computer to the other, encrypted, like the chat. It never passes through the server.
- One screen is shared: the one picked in the system window. To share another one, start a new session.
- The mouse pointer of the host is shown in the picture.
- On Windows, while the host's screen is locked or the Ctrl+Alt+Del screen is open, the client sees a black picture, and these screens are never sent. The picture comes back when the host returns to the desktop.
- User Account Control (administrator) prompts are hidden the same way only when Windows dims the desktop for them, which is the default setting. If UAC is set to "do not dim my desktop", the prompt appears on the shared screen and the client can see it.
- On Windows 10, a yellow border around the shared screen shows that it is being captured.
- The picture is sent at up to 30 frames per second and about 2 Mbit/s. On a slow network it can look blurry for a moment. After a network problem, the picture recovers by itself within a second or two.
- The screen is never saved to a file or written to a log by LightRDP.
- A host or client from an older version connects without screen sharing: only the chat opens.
- The client can only watch. Controlling the mouse and keyboard is not available yet.
