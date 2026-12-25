# 0015: Screen sharing on Windows

| Field | Value |
|---|---|
| Status | In review |
| Author | ArthurLoffi |
| Created | 2026-12-17 |
| Pull request | https://github.com/ArthurLoffi/LightRDP/pull/29 |

<!--
Status values:
- Draft: still being written, do not implement.
- Approved: ready to be implemented with /implement.
- In review: implemented, pull request open.
- Done: merged. Move the file to specs/done/.
-->

## Goal
Bring the screen sharing of spec 0014 to Windows: `lightrdp host` on Windows captures and shares its screen, and `lightrdp join` on Windows shows the host's screen in a window, with the same flow, messages and limits as on Linux, between any mix of Windows and Linux computers.

## Context
Spec 0014 (`specs/0014-screen-sharing.md`, PR #28) added screen sharing on Linux only. On Windows, LightRDP still only opens the chat: `docs/app/screen/README.md` says "On Windows, LightRDP only opens the chat", and `docs/app/getting_started.md` says the Windows host is asked `Accept "<YOUR_ID>" with this code? [y/N]`.

Facts from the current code that shape the design:
- `internal/screen` already defines the platform-neutral contracts: `Capturer`, `Encoder`, `Viewer`, `Frame` (4 bytes per pixel, `PixelFormatBGRX` or `PixelFormatRGBX`), `FrameRate` (30), `Bitrate` (2 Mbit/s), `MaxWidth`/`MaxHeight` (7680 x 4320), and the three error prefixes (`screen capture unavailable: `, `screen encoder failed: `, `screen viewer unavailable: `).
- The Linux backend is behind `//go:build linux && cgo`: PipeWire capture through the XDG ScreenCast portal (`portal_linux.go`, `pipewire_capture_linux.go`), OpenH264 encoder and decoder through cgo and `pkg-config` (`openh264_encoder_linux.go`, `openh264_decoder_linux.go`), and a Gio window (`gio_viewer_linux.go`) that uses the OpenH264 decoder.
- Every other system uses `unsupported.go` (`//go:build !linux || !cgo`): `Supported = false`, and `CheckCapture`/`CheckViewer`/`NewCapturer`/`NewEncoder`/`NewViewer` return `not supported on this system`.
- `internal/client` does not depend on the platform: `systemScreenBackend()` returns `nil` when `screen.Supported` is false, `Run` calls `checkScreen(mode)` only when the backend exists, and the host's question names the screen only when `s.share != nil` (`session.go`). The capture loop, RTCP/PLI handling, the joiner's single-track claim, the depacketizer limits (`maxAccessUnitSize`) and the session stop paths are shared code from spec 0014 and need no change.
- The track uses H.264 Constrained Baseline, `profile-level-id=42e01f`, `packetization-mode=1` (`screenCodec` in `screen_share.go`). A Windows encoder must produce, and a Windows decoder must accept, that profile, so that Windows and Linux computers can share with each other.
- Release builds (`.goreleaser.yaml`, spec 0011): Linux is built with `CGO_ENABLED=1` on the Ubuntu runner; Windows is cross-compiled from the same Ubuntu runner with `CGO_ENABLED=0`. CI (`.github/workflows/`) only runs on `ubuntu-latest` and never runs a Windows test.
- Gio (`gioui.org v0.10.3`, already a dependency) supports Windows without cgo.
- `lightrdp host --help` already says "Accepting opens a chat and shares your screen until the session ends." on every system, which is wrong on Windows today.

## Scope
### In scope
- Screen capture on a Windows host, with the same start and stop rules as spec 0014 (only after both confirmations; stops with the session).
- H.264 encoding on a Windows host, compatible with `screenCodec` (Constrained Baseline `42e01f`).
- H.264 decoding and a Gio window on a Windows joiner, with the same title (`LightRDP - <HOST_ID>`) and behavior as on Linux (closing it ends the session).
- Startup checks on Windows: `lightrdp host` refuses to start when the screen cannot be captured, and `lightrdp join` refuses to start when no window can be shown, like on Linux.
- Sessions between any mix of systems: Windows to Windows, Windows to Linux, Linux to Windows.
- Windows build and release changes needed for the chosen libraries (`.goreleaser.yaml`, CI).
- Documentation: `docs/app/screen/README.md`, `docs/app/getting_started.md`, `docs/app/README.md`, `docs/errors/screen_*.md`, `README.md`, `CHANGELOG.md`.

### Out of scope
- Remote control (mouse and keyboard).
- Audio.
- Windows on `arm64` or 32-bit (spec 0011 only ships `windows/amd64`).
- macOS.
- Capturing the secure desktop (UAC prompts, the lock screen, Ctrl+Alt+Del screen) or running the host as a Windows service.
- Changes to the shared session flow, the codec, the frame rate, the bitrate or the signaling (spec 0014 values stay).

## Requirements
1. On Windows `amd64` only (build tag `windows && amd64`), `screen.Supported` is `true`, and `NewCapturer`, `NewEncoder`, `NewViewer`, `CheckCapture` and `CheckViewer` use the Windows backend. The contracts in `internal/screen/screen.go` do not change.
2. The Windows capturer uses Windows.Graphics.Capture and returns frames in `PixelFormatBGRX` or `PixelFormatRGBX`, with the mouse cursor drawn, at the native resolution of the shared monitor (the process is DPI aware, so the picture is not scaled down), within `MaxWidth` x `MaxHeight`; a larger monitor fails with `screen capture unavailable: unsupported picture size`, like on Linux.
3. The shared monitor is the one the host picks in the Windows.Graphics.Capture picker (`GraphicsCapturePicker`), shown by `NewCapturer` after both confirmations, never before. If the host closes or cancels the picker, or selects nothing, `NewCapturer` fails with `screen capture unavailable: screen sharing was cancelled` (same text as Linux) and the session ends; LightRDP never falls back to a default monitor.
4. The Windows encoder and decoder use Media Foundation (H.264 MFT). The encoder produces Annex B H.264 access units, Constrained Baseline `42e01f`-compatible, at `screen.FrameRate` and `screen.Bitrate`, honours `ForceKeyframe`, and can be decoded by the Linux OpenH264 decoder. The Windows decoder decodes what the Linux OpenH264 encoder produces.
5. The capturer and the encoder are opened only by the capture goroutine after both confirmations, and closed by it, exactly as on Linux (`screenShare.run`). Each Windows object (capturer, encoder, decoder) owns one worker goroutine that calls `runtime.LockOSThread` and `CoInitializeEx(COINIT_MULTITHREADED)`, creates, uses and releases all its native objects on that thread, then calls `CoUninitialize`. Public methods pass requests to the worker over channels. No D3D device or context is shared between objects, and `Frame` stays CPU pixels. Capture callbacks (`FrameArrived`) write an internal buffer under a mutex, and `Next` copies it into the Go-owned reusable buffer. Closing the decoder waits until the MFT is released. `screenView.stop` keeps waiting for the reader before closing the viewer.
6. Every native wait in the Windows backend is limited to about `screen.FrameInterval` and checks `ctx` (or the worker's stop signal) between waits. `NewCapturer` and `Next` return soon after `ctx` is cancelled, including while the picker is open and while capture is interrupted. The first frame has a deadline, like `firstFrameTimeout` on Linux. `Encode` never waits for the output of the frame it was just given: it returns the output that is ready, or an empty result. `Close` stops the worker and releases every native resource in bounded time, so the next `NewCapturer` succeeds.
7. When capture is temporarily impossible (for example a UAC prompt, the lock screen, Ctrl+Alt+Del, a full-screen exclusive application or a display mode change), the session stays open and the host sends a black frame at the shared monitor's size until capture comes back. It never sends a picture of the secure desktop. If the shared monitor is gone for good (for example unplugged) and capture cannot resume, the session ends with `screen capture unavailable: the screen capture stopped`.
8. `CheckCapture` on Windows only checks that capture is possible: the process is not in session 0, an interactive desktop is attached, Windows.Graphics.Capture is supported, and a Media Foundation H.264 encoder is available. It never opens a capture session and never reads a pixel. It fails with `screen capture unavailable: <detail>` or `screen encoder failed: no H.264 encoder`, and `lightrdp host` then refuses to start. `CheckViewer` checks that a window can be opened and that a Media Foundation H.264 decoder is available; it fails with `screen viewer unavailable: <detail>`, and `lightrdp join` then refuses to start. Inside a Remote Desktop (RDP) session, the host tries to capture like on the console.
9. Every decoder (Linux and Windows) runs `checkFrameSize` on the output picture size before allocating, and fails with `screen viewer unavailable: unsupported picture size`. The Windows decoder checks that the output buffer is at least `pitch*height*3/2` bytes, refuses a negative pitch, checks again on `MF_E_TRANSFORM_STREAM_CHANGE`, returns `ErrPictureLost` for a bad or incomplete access unit, returns no picture and no error when it needs more input, and returns a fixed-detail `screen viewer unavailable: <detail>` for any other failure.
10. System libraries (Media Foundation, Direct3D, WinRT) are loaded only from the Windows system directory (`windows.NewLazySystemDLL`), never from the current folder or `PATH`. No third-party DLL is loaded.
11. `<detail>` in every new error is a fixed text chosen by LightRDP (no raw `HRESULT` message text, file path or third-party library output), so the errors stay safe to print and documented in `docs/errors/`.
12. Screen content is never written to disk or logged, like on Linux.
13. The host's question on Windows becomes `Accept "<ID>" and share your screen with this code? [y/N]`, and `lightrdp host --help` stays as it is (it already says the screen is shared).
14. The Windows release keeps a single `lightrdp.exe` in `lightrdp_<VERSION>_windows_amd64.zip`, still built with `CGO_ENABLED=0` from the Ubuntu runner: the system APIs are called through `golang.org/x/sys/windows`, COM and WinRT vtables.
15. Shared code from spec 0014 that is not Linux-specific (the Gio viewer) moves to a file both systems build, behind a small decoder abstraction, without changing its behavior on Linux.
16. A new `windows-latest` CI job runs `go vet ./...` and `go test -race ./...` on Windows; tests that need a real display or the picker are skipped there and run manually. The shared client tests keep running on Linux.

## User experience
Same as on Linux (`docs/app/screen/README.md`). On a Windows host, after a request:
```
Safety code: 482 913
Accept "JOINER" and share your screen with this code? [y/N]
```
After both people answer `y`:
```
 DataChannel 'chat' open! Type messages:
Sharing your screen with "JOINER".
```
On a Windows joiner, a window called `LightRDP - HOST` opens with the host's screen, and the terminal shows:
```
 DataChannel 'chat' open! Type messages:
Showing the screen of "HOST".
```
After both answers, the Windows picker opens on the host to choose a monitor; closing it ends the session with `screen capture unavailable: screen sharing was cancelled`. While the host's screen is locked or a UAC prompt is open on the dimmed (secure) desktop, the default UAC setting, the joiner sees a black picture. When the session ends, both show `Screen sharing stopped.` No new flag.

## Technical design
- `internal/screen`:
  - `unsupported.go`: build tag becomes `!(windows && amd64) && !(linux && cgo)`.
  - `supported_windows.go` (`//go:build windows && amd64`; every Windows backend file uses the same tag): `Supported = true`, `CheckCapture`, `CheckViewer`, `NewCapturer`, `NewEncoder` for Windows.
  - `desktop_capture_windows.go`: the Windows.Graphics.Capture capturer (`GraphicsCapturePicker` with `IInitializeWithWindow` on a hidden window, `Direct3D11CaptureFramePool`, `GraphicsCaptureSession` with the cursor on), called through `golang.org/x/sys/windows`, COM and WinRT vtables, without cgo. It owns its locked worker thread, copies each frame to CPU memory under a mutex, and produces a black frame while capture is interrupted.
  - `h264_encoder_windows.go` and `h264_decoder_windows.go`: the Media Foundation H.264 encoder and decoder MFTs (BGRX to NV12 conversion on the CPU for the encoder, NV12 to RGBA for the decoder), each on its own locked worker thread.
  - `gio_viewer_linux.go` becomes `gio_viewer.go` (`//go:build (linux && cgo) || windows`), using an unexported `decoder` interface (`decode([]byte) (*image.RGBA, error)`, `close()`) that `openH264Decoder` on Linux and the Windows decoder both implement; both run `checkFrameSize` before allocating.
  - Tests: `*_windows_test.go` for the capturer (frame size and format), the encoder (output is Annex B, Constrained Baseline, keyframe on `ForceKeyframe`), and an encode/decode round trip; a shared test vector (an access unit produced by OpenH264 on Linux, committed as test data) checks that the Windows decoder reads the Linux encoder's output.
- `internal/client`: no change expected. `systemScreenBackend`, `checkScreen` and the question text already follow `screen.Supported`.
- `internal/cli`: no change (`lightrdp host --help` already names the screen).
- `internal/signaling`, `internal/server`, `internal/peer`: no change.
- Build: `.goreleaser.yaml` keeps the `lightrdp-windows` build with `CGO_ENABLED=0`. `.github/workflows/ci.yml` gets a new `windows-latest` job (`go vet ./...`, `go test -race ./...`).
- Data flow: unchanged from spec 0014; only the capturer, encoder, decoder and window back ends differ.

## Errors
No new prefixes: the three errors of spec 0014 are reused, with new `<detail>` texts documented in their pages.

| Message | Cause | Solution |
|---|---|---|
| `screen capture unavailable: no interactive desktop` | `lightrdp host` runs as a service, in session 0, or without a desktop attached. | Run `lightrdp host` from a signed-in Windows desktop. |
| `screen capture unavailable: cannot capture the screen` | Windows.Graphics.Capture is not supported, or failed to start (for example an unsupported graphics driver). | Use Windows 10 version 1903 or later and update the graphics driver. |
| `screen capture unavailable: screen sharing was cancelled` | The host closed the Windows screen picker without choosing a screen (already documented on Linux). | Choose a screen in the picker that appears after both people answer `y`. |
| `screen capture unavailable: the screen capture stopped` | The shared monitor is gone (for example unplugged) and capture could not resume. | Start a new session. |
| `screen encoder failed: no H.264 encoder` | No Media Foundation H.264 encoder (for example Windows N/KN without the Media Feature Pack). `lightrdp host` refuses to start. | Install the Media Feature Pack. |
| `screen viewer unavailable: no H.264 decoder` | No Media Foundation H.264 decoder (same cause). `lightrdp join` refuses to start. | Install the Media Feature Pack. |
| `screen viewer unavailable: unsupported picture size` | The host sent a picture larger than 7680 x 4320 pixels, or one the decoder cannot show. | Share a smaller screen. |
| `screen viewer unavailable: cannot open a window` | Gio could not open a window (already documented on Linux). | Run `lightrdp join` from a signed-in Windows desktop. |

The `not supported on this system` detail stays for other systems (and for Windows `arm64`/32-bit, which are not built). 

## Breaking changes
- On Windows, accepting a request on the host now also shares the screen, and the question becomes `Accept "<ID>" and share your screen with this code? [y/N]` instead of `Accept "<ID>" with this code? [y/N]`. Same change spec 0014 made on Linux.
- On Windows, `lightrdp host` refuses to start with `screen capture unavailable: <detail>` when the screen cannot be captured (for example as a service, in session 0 or over SSH), and `lightrdp join` refuses to start with `screen viewer unavailable: <detail>` when no window can be opened. Today both start and open the chat.
- On Windows, closing the screen window, or a capture, encoding or display failure, now ends the whole session, chat included (like on Linux).
- A Linux host with a Windows joiner now shows the screen on the joiner; before, the Windows joiner ignored the video track and only the chat opened.
- On Windows N/KN editions, `lightrdp host` and `lightrdp join` refuse to start until the Media Feature Pack is installed.

These change existing features and need the author's approval.

## Dependencies
None. Windows.Graphics.Capture, Direct3D 11 and Media Foundation are Windows system components, called through `golang.org/x/sys/windows` (already a direct dependency). Gio is already a dependency. No new toolchain: Windows stays `CGO_ENABLED=0`. Any new Go module found to be needed during implementation must be approved first.

## Security review
Reviewers run by the security review (`.claude/commands/security.md`). Keep only the ones that apply: `network` (WebSocket and TLS, client and server), `concurrency` (race conditions), `errors` (exceptional conditions and error messages), `logic` (connection flow and business logic).

| Field | Value |
|---|---|
| Reviewers | concurrency, errors, logic |
| Design review | Done (2026-12-17), 4 findings in Open questions |
| Code review | Passed (2026-12-20), 1 recheck, 2 findings fixed |

## Acceptance criteria
- [ ] On Windows, `lightrdp host` shares its screen after both people confirm, and `lightrdp join` shows it in a `LightRDP - <HOST_ID>` window, while the chat keeps working.
- [ ] Windows to Windows, Windows to Linux and Linux to Windows sessions show the picture.
- [x] No picture is captured or sent before both people confirm the safety code.
- [ ] After packet loss, the picture recovers with a new keyframe (PLI), on both encoders.
- [ ] Capture and encoding stop, and their native resources are released, when the session ends, the request is refused or times out, or the program exits.
- [ ] A Windows host run as a service or without a desktop refuses to start with the documented error; a Windows joiner without a window refuses to start.
- [ ] During a capture interruption (UAC prompt with the default UAC setting, lock screen) the session stays open, the joiner sees a black picture, the secure desktop is never sent, and ending the session still works at once.
- [ ] Closing the screen picker on a Windows host ends the session with `screen capture unavailable: screen sharing was cancelled`.
- [ ] Every native object of the Windows backend is used from one locked OS thread.
- [ ] Every decoder rejects a picture larger than `MaxWidth` x `MaxHeight` with `screen viewer unavailable: unsupported picture size`.
- [ ] On a Windows system without a Media Foundation H.264 encoder or decoder, `lightrdp host` and `lightrdp join` refuse to start with the documented error.
- [x] Native libraries are loaded only from the Windows system directory.
- [x] Screen content is never written to disk or logged.
- [ ] The Windows release is built by GoReleaser and passes CI, including the Windows tests.
- [x] `docs/app/screen/README.md`, `docs/app/getting_started.md`, `docs/app/README.md`, `docs/errors/screen_*.md`, `README.md` and `CHANGELOG.md` are updated.

## Test plan
- Automated tests:
  - `internal/screen` on Windows: capturer returns frames of the monitor's size and a supported format; encoder returns Annex B Constrained Baseline access units and a keyframe after `ForceKeyframe`; encode/decode round trip; the Windows decoder decodes the committed OpenH264 test vector; `NewCapturer`/`NewEncoder` fail with the documented prefixes when the backend is unavailable (simulated through the same seams the Linux tests use).
  - `internal/screen` on Linux: the Gio viewer move keeps the Linux tests passing; the Linux decoder decodes a committed access unit produced by the Windows encoder.
  - Thread ownership: a seam records `GetCurrentThreadId` for every native call; each object uses one thread when called from several goroutines; `-race` with `Encode` reading while frame callbacks arrive.
  - Bounded waits: a seam that never delivers a frame (as during the lock screen), then `ctx` cancelled: `Next` and `Close` return in under 1 s, and black frames are produced meanwhile; a fake asynchronous encoder that never outputs: `Encode` returns within one frame interval; `NewCapturer` twice after `Close` succeeds.
  - Picker: a fake picker that returns cancel makes `NewCapturer` fail with `screen capture unavailable: screen sharing was cancelled`.
  - Decoder limits: committed access units with an SPS of 8192x4352 fail with `screen viewer unavailable: unsupported picture size` on both decoders; a mid-stream resolution change is checked again; truncated or garbage access units return `ErrPictureLost` without a panic.
  - Startup checks: a missing encoder or decoder (through a seam) makes `CheckCapture`/`CheckViewer` fail with the documented error; `CheckCapture` never acquires a frame.
  - `GOOS=windows GOARCH=386 go vet ./internal/screen` builds the unsupported backend.
  - `internal/client`: the existing spec 0014 tests keep passing unchanged, with `-race`.
  - `GOOS=windows go vet ./...` and `go test ./...` on a Windows runner.
- Manual tests: Windows 10 and Windows 11 machines, and one Linux machine, on the same network: each pair in both directions; confirm the code, check the picture and the delay, move windows, play a video, open a UAC prompt and lock the screen on the host, change the display scale and resolution during a session, unplug a monitor, close the window on the joiner, press `Ctrl+C` on each side, run `lightrdp host` over SSH and as a scheduled task without a desktop, and check CPU use after the session ends.

## Open questions
- Capture API: DXGI Desktop Duplication (Windows 8+, fast, GPU frames, no system border, does not see the secure desktop), Windows.Graphics.Capture (Windows 10 1903+, shows a yellow border on Windows 10 that tells the host the screen is being captured, has a system picker), or GDI `BitBlt` (simplest, slow at 30 fps on large screens)? Windows.Graphics.Capture
- Which monitor is shared on Windows? Spec 0014's answer was "all of them", but the Linux version shares the one picked in the system picker. Options: the primary monitor, all monitors joined into one picture (may exceed `MaxWidth`), the Windows.Graphics.Capture picker (like Linux), or a question in the terminal after both confirmations. the Windows.Graphics.Capture picker
- H.264 encoder and decoder: Media Foundation (built into Windows, no extra file, hardware encoders when available, missing on Windows N/KN editions without the Media Feature Pack) or Cisco's OpenH264 DLL (same encoder as Linux, but the user must download it from Cisco for the patent license to apply, so it cannot be shipped in the zip)? Media Foundation 
- If a DLL is used: where is it looked for (next to `lightrdp.exe` only, or a fixed folder), and is it checked against a known SHA-256 or Cisco's signature before loading? Next to lightrdp.exe and use a known SHA-256 before loading. Not applicable: Media Foundation was chosen, no DLL is shipped or loaded.
- Build: keep `CGO_ENABLED=0` for Windows and call the system APIs through `golang.org/x/sys/windows` and COM vtables (no new toolchain, more hand-written bindings), or enable cgo on Windows with mingw-w64 on the Ubuntu runner, or build Windows on a `windows-latest` runner? Installing mingw-w64 or adding a runner changes CI and the release (spec 0011). Keep the CGO_ENABLE=0, and call system API through golang.org/x/sys/windows
- CI: add a `windows-latest` job that runs `go test ./...` on Windows? GitHub's Windows runners have no physical display; capture tests may need to be skipped there and run manually. Yes, do a new windows-latest
- Capture interruptions (UAC prompt, lock screen, Ctrl+Alt+Del, full-screen exclusive applications, display mode change): keep the session and send nothing (or a black frame) until capture comes back, or end the session with `screen capture unavailable: the screen capture stopped`? Keep the session, and keep a black frame until the capture comes back
- Should `lightrdp host` refuse to start inside a Remote Desktop (RDP) session, or try to capture it? Try to capture it
- Minimum Windows version: Windows 10 (as Go 1.26 requires), or a newer build if Windows.Graphics.Capture is chosen? The application is for Windows 10+ systems, is not needed to change the code for windows 8, 7... versions
- Should the host's mouse cursor be drawn in the shared picture? The Linux portal includes it depending on the desktop. Yes

Design review findings (2026-12-17):
- **errors-1 (Medium):** Today the picture size check (`checkFrameSize`) runs only inside the Linux decoder (`openh264_decoder_linux.go`), not in the Gio viewer that the spec moves behind a `decoder` interface. Nothing requires the Windows decoder to check sizes. A malicious host can send an SPS with a huge picture size, or change resolution mid-stream; a Media Foundation decoder read through `unsafe` (NV12 pitch, padded height, negative pitch) can then read out of bounds or run out of memory and crash the joiner, or map the unsupported size to `ErrPictureLost` so `screenView.read` asks for keyframes forever with a frozen window and no error. Should the spec require that every decoder runs `checkFrameSize` on the output size before allocating (failing with `screen viewer unavailable: unsupported picture size`), checks that the buffer is at least `pitch*height*3/2`, refuses a negative pitch, checks again on `MF_E_TRANSFORM_STREAM_CHANGE`, and defines which results are `ErrPictureLost`, "needs more input" (`nil, nil`) and fatal (with a fixed detail)? Optionally also check the size in the shared `gioViewer.Show`. Tests: committed access units with an SPS of 8192x4352 and above the Media Foundation limit, a mid-stream resolution change, and truncated or garbage access units returning `ErrPictureLost` without a panic. Every decoder needs to run `checkFrameSize` (Requirement 9).
- **errors-4, logic-2, concurrency-3 (Medium):** `screenShare.stop` waits for the capture goroutine with no timeout, and `closePeer` calls it every time a session ends. Several options in this spec block without limit and ignore `ctx`: `AcquireNextFrame(INFINITE)`, keeping the session open while capture is interrupted, a modal Windows.Graphics.Capture picker inside `NewCapturer`, an asynchronous hardware Media Foundation encoder whose `Encode` waits for the output of the frame just given, or a `Close` that waits for a blocked worker. Example: the host's screen is locked and the joiner disconnects; the host never returns to `Waiting for connections...` and `Ctrl+C` hangs. Should Requirement 6 (and a new encoder rule) say that every native wait is limited to about `FrameInterval` and checks `ctx` between waits; that `NewCapturer` and `Next` return soon after `ctx` is cancelled, including with the picker open and during an interruption; that `ACCESS_LOST` is retried within a limit or ends with `screen capture unavailable: the screen capture stopped`; that the first frame has a deadline like `firstFrameTimeout` on Linux; that `Encode` never waits for the output of the frame it was given (returns ready output or nothing); and that `Close` stops the worker in bounded time so the next `NewCapturer` does not fail with `DXGI_ERROR_NOT_CURRENTLY_AVAILABLE`? No change to `internal/client`. Tests: a seam returning `DXGI_ERROR_WAIT_TIMEOUT` or `ACCESS_LOST` forever, then `ctx` cancelled, `Next` and `Close` return in under 1 s; a fake asynchronous encoder that never outputs, `Encode` returns within one frame interval; `NewCapturer` twice after `Close` succeeds; a client test with a capturer that blocks until `ctx` is done, `dropAttempt` returns. Accepted (2026-12-20): the suggested fix, see Requirement 6.
- **concurrency-1, concurrency-2 (Medium):** Requirement 5 says native objects live on "one locked OS thread", but the calls come from shared code the spec leaves unchanged: `screenShare.run` is a normal goroutine, so `NewCapturer`, `Next`, `NewEncoder`, `Encode`, `ForceKeyframe` and `Close` run on any runtime thread with no `CoInitializeEx`; `SetThreadDesktop`/`OpenInputDesktop` would attach a random thread; a D3D device could be shared between capturer and encoder; a Windows.Graphics.Capture `FrameArrived` callback on a thread-pool thread can overwrite the buffer while `Encode` reads `Frame.Pixels` (torn frame). On the joiner, the decoder is created on the session goroutine (`NewViewer`), used on the pion `OnTrack` reader goroutine (`Show`) and closed on the session goroutine, and Requirement 5 does not cover it. Result: intermittent native crashes on host and joiner. Should the spec say that each Windows object (capturer, encoder, decoder) owns one worker goroutine that calls `runtime.LockOSThread` and `CoInitializeEx(COINIT_MULTITHREADED)`, creates, uses and releases its native objects, then calls `CoUninitialize`; that public methods pass requests to it over channels; that no D3D device is shared between objects and `Frame` stays CPU pixels; that callbacks write an internal buffer under a mutex and `Next` copies it out (like `lrdp_capture_take` on Linux); that closing the decoder waits until the MFT is released; and that `screenView.stop` keeps waiting for the reader before closing the viewer? Tests: calls from several goroutines with a seam recording `GetCurrentThreadId` (one thread per object), and `-race` with `Encode` reading while callbacks arrive. Accepted (2026-12-20): the suggested fix, see Requirement 5.
- **logic-1 (Medium):** The monitor choice has no fail-closed rule. If the Windows.Graphics.Capture picker is chosen, the spec does not say what happens when the host cancels it; an implementation could fall back to the primary monitor and share a screen the host refused (Linux ends the session, and `docs/app/screen/README.md` promises that). A question in the terminal after both confirmations conflicts with the session flow: once confirmed, `session.loop` sends stdin to the chat, so the monitor answer could reach the joiner as a chat message, or a chat line could be read as the choice. Sharing all monitors contradicts the README ("One screen is shared") and can exceed `MaxWidth` after the host already agreed. Should the spec say that cancelling or selecting nothing ends the session with `screen capture unavailable: screen sharing was cancelled`, never falling back to a default monitor; drop the terminal-question option (or list it as a change to the shared session flow that needs approval); and update the README's promise if the primary monitor or all monitors is chosen? Test: a fake picker returning "cancel" makes `NewCapturer` fail with that error, and a client test checks the session ends without frames sent. If the host closes the picker, the session ends (Requirement 3).
- Dropped by the triage, added to the requirements by the author (2026-12-20): check the H.264 encoder and decoder when `lightrdp host` and `lightrdp join` start (Requirement 8), and build the Windows backend only for `windows && amd64` (Requirement 1, Technical design). `CheckCapture` never opens a capture (Requirement 8).
