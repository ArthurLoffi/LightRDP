# 0014: Live screen sharing from the host

| Field | Value |
|---|---|
| Status | In review |
| Author | ArthurLoffi |
| Created | 2026-12-11 |
| Pull request | https://github.com/ArthurLoffi/LightRDP/pull/28 |

<!--
Status values:
- Draft: still being written, do not implement.
- Approved: ready to be implemented with /implement.
- In review: implemented, pull request open.
- Done: merged. Move the file to specs/done/.
-->

## Goal
During a session, `lightrdp host` captures its screen, encodes it as H.264 and sends it live to `lightrdp join` over the peer-to-peer connection as a WebRTC video track (`webrtc.NewTrackLocalStaticSample`), so the person helping can see the host's screen.

## Context
LightRDP is a remote help desk tool, but today a session only opens a text chat (`internal/client/chat.go`). `docs/app/README.md` lists "How to share resources as the host" as not available yet. Seeing the screen is the first step of remote help; remote control (mouse and keyboard) builds on it later.

Facts from the current code that shape the design:
- The host is the offerer: `session.onConnect` creates the `chat` DataChannel and calls `peer.CreateOffer`. The joiner is the answerer (`peer.HandleOffer`) and receives the channel through `OnDataChannel`. A video track must be added on the host before `CreateOffer` so it is part of the offer; the joiner cannot add a new media section in its answer.
- `internal/peer.Peer` hides `*webrtc.PeerConnection`; it has no method to add a track or to receive one (`OnTrack`).
- The DTLS connection is up as soon as the peer state is `connected`, which is **before** the safety code is shown and confirmed. The chat only opens when `chat.openIfReady` sees: handshake done, channel open, local and remote confirmation. Media RTP sent over SRTP would flow as soon as DTLS is up, so sending frames must be gated on the same condition, not on the peer state.
- The host accepts a request by answering `y` to `Accept "<ID>" with this code? [y/N]` (`session.askSafetyCode`). Today that only opens a chat. `lightrdp host --help` says "nothing is shared before you accept it with y".
- One session at a time: `session.dropAttempt` closes the peer and resets the state; `session.close` closes the peer when `Run` returns. Anything started for a session (capture, encoder) must stop on both paths.
- Signaling only relays SDP and candidates; the payload is not decoded by the server. Both sides limit a WebSocket message to 64 KiB (`maxMsgSize` in `internal/server/client.go` and `internal/transport/ws.go`). An offer with one extra video section stays far below that.
- The current dependencies (`go.mod`) contain neither a screen capture library nor an H.264 encoder or decoder. `pion/webrtc` only packetizes H.264 samples into RTP; it does not encode or decode.
- The CLI is terminal only; there is no window in which the joiner could show video.

## Scope
### In scope
- Screen capture on the host, from the moment the session is confirmed by both sides (the same moment the chat opens) until the session ends.
- H.264 encoding on the host, sent as samples on a `TrackLocalStaticSample` added to the peer connection before the offer.
- Receiving the track on the joiner and showing it live (how it is shown is an open question).
- Keyframe on request: when the joiner sends a PLI (Picture Loss Indication), the host sends a new keyframe, so the picture recovers after packet loss.
- Stopping capture and encoding when the session ends, the peer connection fails or closes, or the program exits.
- Usage documentation in `docs/app/screen/README.md`, errors in `docs/errors/`, `README.md` and `CHANGELOG.md`.

### Out of scope
- Remote control (mouse and keyboard input from the joiner).
- Audio.
- File transfer and clipboard (spec 0001).
- Sharing from the joiner to the host.
- Codecs other than H.264, adaptive bitrate beyond what the encoder offers by default, and simulcast.
- Sending video through the signaling server or any relay (TURN). Video only travels over the peer-to-peer connection.
- Recording the session.

## Requirements
1. The host adds one video track (`webrtc.MimeTypeH264`, clock rate 90000) to the peer connection before `CreateOffer`, with direction `sendonly`. The joiner receives it as `recvonly`.
2. The host starts capturing and writing samples only after the session is confirmed by both sides (handshake done, local and remote confirmation, same condition as `chat.openIfReady`). No frame, not even a keyframe or a blank frame, is sent before that.
3. The joiner shows frames only after its own session is confirmed by both sides. RTP that arrives before that is read and dropped.
4. Each encoded frame is written with `WriteSample` with its real duration (time since the previous frame), so playback speed matches capture.
5. The host reads RTCP from the track's `RTPSender` for the whole session, and forces a keyframe when it receives a PLI or FIR.
6. Capture, encoding and RTCP reading stop, and their goroutines end, when the attempt is dropped (`dropAttempt`), when the session ends (`session.close`), when the peer connection is `failed` or `closed`, or when the context is cancelled. No sample is written to a peer connection after it was closed.
7. The host never shares the screen of a previous or a different session: capture is tied to one `peer`/`chat` pair, the same way `safetyHandshakeResult` is tied to its `chat`.
8. A capture, encoding or viewer failure shows an error and ends the session on that side, chat included (see the answered open questions).
9. The joiner ignores any track that is not the expected H.264 video track, and the host ignores any track offered by the joiner.
10. Screen content is never written to disk or logged by LightRDP.
11. The new errors are documented in `docs/errors/`, and the feature in `docs/app/screen/README.md`, linked from `docs/app/README.md` and `README.md`.

## User experience
Host, after both people confirm the safety code:
```
 DataChannel 'chat' open! Type messages:
Sharing your screen with "JOINER".
```
When the session ends:
```
Screen sharing stopped.
```

Joiner, after both people confirm the safety code:
```
 DataChannel 'chat' open! Type messages:
Showing the screen of "HOST".
```
How the joiner sees the video (a window, an external player, or another way) and any new flags are open questions. The chat keeps working in the terminal on both sides.

The text of the host's prompt and of `lightrdp host --help` may need to say that accepting shares the screen (open question).

## Technical design
- `internal/peer`:
  - `AddVideoTrack(track webrtc.TrackLocal) (*webrtc.RTPSender, error)`: wraps `pc.AddTrack`, or `AddTransceiverFromTrack` with `RTPTransceiverDirectionSendonly`.
  - `OnTrack(fn func(*webrtc.TrackRemote, *webrtc.RTPReceiver))`: wraps `pc.OnTrack`.
  - The joiner must offer to receive H.264: the default `MediaEngine` of `webrtc.NewPeerConnection` already registers H.264, so no API change is expected; if a custom `MediaEngine` is needed it lives in `peer.New`.
- New package `internal/screen`:
  - `Capturer` interface (`Next(ctx) (Frame, error)`, `Close() error`) for the real screen and a fake in tests.
  - `Encoder` interface (`Encode(Frame) ([]byte, error)`, `ForceKeyframe()`, `Close() error`) that returns Annex B H.264 access units, for the real encoder and a fake in tests.
  - `Viewer` interface on the joiner side (shows H.264 frames), for the real viewer and a fake in tests.
- New file `internal/client/screen_share.go`:
  - Host: `screenShare` owns the `TrackLocalStaticSample`, the `RTPSender`, the capturer and the encoder. `session.onConnect` creates the track and adds it before `CreateOffer`. It starts the capture loop when the chat reports that the session is confirmed, and stops it from `dropAttempt` and `close`.
  - Joiner: `session.join` registers `OnTrack`; frames are read with `TrackRemote.ReadRTP`, depacketized (`pion/rtp/codecs.H264Packet`, already an indirect dependency) and passed to the `Viewer` only after the session is confirmed.
- `internal/client/chat.go`: `openIfReady` notifies the session that it is confirmed (a callback or a channel, like `report`), so screen sharing starts at the same moment as the chat, from the session loop.
- `internal/signaling`: no change. No new message type: the track is negotiated in the existing offer and answer.
- `internal/server`: no change.
- Data flow: screen, `Capturer`, `Encoder` (H.264), `TrackLocalStaticSample.WriteSample`, RTP over SRTP (same DTLS connection as the chat), `TrackRemote.ReadRTP` on the joiner, H.264 depacketizer, `Viewer`.

## Errors
| Message | Cause | Solution |
|---|---|---|
| `screen capture unavailable: <detail>` | The host cannot capture the screen: no graphical session (SSH, service, headless server), Wayland without screen capture permission, or macOS screen recording permission not granted. | Run `lightrdp host` in a desktop session, and grant the screen recording permission. |
| `screen encoder failed: <detail>` | The H.264 encoder could not start or failed while encoding. | Restart the host; check that the encoder required by the chosen library is installed. |
| `screen viewer unavailable: <detail>` | The joiner cannot show the video (for example no graphical session, or the external player is missing). | Run `lightrdp join` in a desktop session, or install the required player. |

The exact messages depend on the open questions about libraries and the joiner's viewer. Each one gets a page in `docs/errors/`.

## Breaking changes
- Accepting a request on the host (`y`) now also shares the host's screen, not only the chat. The host's prompt and `lightrdp host --help` ("nothing is shared before you accept it with y") may change. This changes an existing feature and needs the author's approval (see open questions).
- A host and a joiner of different versions: an older joiner answers the new offer without receiving video (the chat still works); an older host sends no video to a new joiner. Whether this needs a message or a version check is an open question.
- No change to flags, signaling messages or the server.

## Dependencies
New dependencies are needed and must be chosen and approved before implementation (open questions):
- A screen capture library for the host (for example `github.com/kbinani/screenshot`, which uses X11 on Linux and has no Wayland support).
- An H.264 encoder for the host. There is no mature pure Go encoder: the options are cgo bindings (OpenH264 or x264, for example through `github.com/pion/mediadevices`) or an external `ffmpeg` process.
- An H.264 decoder and a way to show video on the joiner (cgo bindings, a GUI library, or an external player such as `ffplay`).
- `github.com/pion/rtp` moves from indirect to direct (already in `go.mod`).

cgo dependencies affect the release build in spec 0011 (cross compilation for every OS).

## Security review
Reviewers run by the security review (`.claude/commands/security.md`). Keep only the ones that apply: `network` (WebSocket and TLS, client and server), `concurrency` (race conditions), `errors` (exceptional conditions and error messages), `logic` (connection flow and business logic).

| Field | Value |
|---|---|
| Reviewers | concurrency, errors, logic |
| Design review | Done (2026-12-11), 8 findings in Open questions |
| Code review | Passed (2026-12-12), 2 rechecks, 3 findings fixed |

## Acceptance criteria
- [x] The host's offer contains one H.264 video section, `sendonly` on the host and `recvonly` on the joiner.
- [x] No RTP packet with video is sent before both people confirm the safety code.
- [x] After both people confirm, the joiner sees the host's screen live, and the chat keeps working.
- [x] After packet loss, the picture recovers with a new keyframe sent on PLI.
- [x] Capture and encoding stop when the session ends, the connection fails or is refused, or the program exits; no goroutine keeps running and no sample is written after the peer is closed.
- [x] A refused or timed out request never starts capture on the host.
- [x] A capture, encoder or viewer failure shows the documented error.
- [x] Screen content is never written to disk or logged.
- [x] `docs/app/screen/README.md`, `docs/errors/`, `README.md` and `CHANGELOG.md` are updated.

## Test plan
- Automated tests:
  - `internal/peer`: two in-process peers; the offerer adds a video track before the offer, the answerer gets `OnTrack` with `video/H264`.
  - `internal/client`: with a fake `Capturer`, `Encoder` and `Viewer`, check that no sample is written before both confirmations, that samples flow after them, that a refusal, a timeout or `dropAttempt` stops the capture loop and never starts it, and that a late frame from a dropped attempt is not written to a new peer.
  - Joiner: RTP received before confirmation is not passed to the `Viewer`; a track with another codec is ignored.
  - PLI from the joiner calls `ForceKeyframe` on the host.
  - Run with `-race`.
- Manual tests: two machines on the same network on each supported OS; start a session, confirm the code, check the picture and the delay, move windows, drop packets (unplug the network for a few seconds), end the session from each side and check that capture stops (screen recording indicator on macOS, CPU use).

## Open questions
- Which screen capture library, and which operating systems and display servers must work in this first version (Windows, macOS, Linux X11, Linux Wayland through the PipeWire portal)? For now, only for linux, and user X11 or Wayland, both are good, but see where the exchange is better
- Which H.264 encoder: cgo (OpenH264, x264) or an external `ffmpeg` process? cgo changes the release build of spec 0011; an external process adds a program the user must install. Use cgo
- How does the joiner show the video: its own window (which GUI library and decoder?), an external player such as `ffplay` reading the stream on stdin, or something else? The CLI has no window today. In a new Windows, see proton repo for this feature, if dont make sense use proton, use Gio
- Frame rate, resolution and bitrate: fixed values (for example 15 fps, the native resolution, about 2 Mbit/s) or flags such as `--fps` and `--max-bitrate`? Fix values, 30fps and 2Mbit/s
- With several monitors, which one is shared: the primary one, all of them, or a `--display` flag? all of them
- Should screen sharing be on by default, with a flag on `lightrdp host` to turn it off (for example `--no-screen`), or does the host choose for each request? By default, the connection open a chat and a screen sharing
- Accepting with `y` now shares the screen. Should the prompt change, for example `Accept "<ID>" and share your screen with this code? [y/N]`, and should `lightrdp host --help` change? This changes an existing feature (breaking). Yes
- Should the host see a permanent sign that the screen is being shared, and be able to stop sharing during a session without ending the chat? No, ending the screen sharing end the connection and the chat
- If capture or encoding fails on the host, or the viewer fails on the joiner: keep the chat open and only stop sharing, or end the session? No, close the session
- Should a host or joiner of an older version be detected and told that screen sharing is not available, or is the silent fallback (chat only) enough? A silent fallback
- Should a host started without a graphical session (for example over SSH) refuse to start, or start with the chat only? Refuse to start

Design review findings (2026-12-11):
- **logic-1 (Medium):** The host's prompt (`Accept "<ID>" with this code? [y/N]`) and `lightrdp host --help` ("nothing is shared before you accept it with y") only describe a chat. A joiner can say "accept so we can chat", and the host's `y` then shares the whole screen. Should a requirement say that the question names screen sharing (for example `Accept "<ID>" and share your screen with this code? [y/N]`), with `lightrdp host --help` and `docs/app/security/README.md` updated to match, or should this be handled with a `--no-screen` flag or a separate question? This is a breaking change to an existing feature.
- **errors-1 (Medium):** The spec does not say when the capturer and encoder are opened. If they are opened in `onConnect`, or `AddVideoTrack` fails there, the error goes up through `handle` and `loop`, and `lightrdp host` exits before the Accept prompt. Any client that knows the host ID could stop a host without a graphical session this way. Should the spec say that (a) capture and encoder availability is checked once when the host starts (refuse to start, or chat only: see the open question above), (b) the capturer and encoder are opened only after both confirmations, never in `onConnect`, and (c) a track setup failure before acceptance goes through `onInvalidRemoteMessage`/`dropAttempt` and never ends `loop`?
- **errors-3, concurrency-2, logic-4 (Medium):** The joiner has SRTP keys as soon as DTLS is up, before the host answers `y`. Requirement 5 reads RTCP "for the whole session", so a PLI sent before confirmation could call `ForceKeyframe` on an encoder that does not exist yet or is closed (panic), or send a frame before confirmation (against Requirement 2). After confirmation, `ForceKeyframe` (RTCP goroutine), `Encode` (capture goroutine) and `Close` (session loop) can run at the same time, which encoder bindings and `ffmpeg` pipes do not allow. A PLI flood turns every frame into a keyframe. Should the spec say that `ForceKeyframe` only sets an `atomic.Bool` that the capture goroutine reads; that the capture goroutine is the only owner of the encoder (it creates it after confirmation and closes it when it exits); that RTCP is read and ignored before confirmation; that at most one keyframe is forced per interval (for example 1 second); that only `io.EOF` or a closed sender ends the RTCP loop; and that stopping cancels, then waits for both goroutines before releasing anything?
- **errors-5, concurrency-3 (Medium):** A host can offer two or more H.264 video sections (still far below 64 KiB). Each one passes Requirement 9, pion starts one `OnTrack` goroutine per track, and two readers feed the same `Viewer` at once (data race, or a crash in a cgo decoder). `session.close` could also close the `Viewer` while an `OnTrack` goroutine is still writing to it, and a handler that reads `s.chat` or `s.peer` races with the session loop. Should the spec say that the handler keeps `*chat` and the peer as local variables (as `startPeer` does); that the joiner accepts exactly one `video/H264` track per peer (claimed with `atomic.Bool.CompareAndSwap`), and other tracks start no reader; that one reader goroutine owns the `Viewer`, creates it after confirmation and closes it when `ReadRTP` fails; and that `session.close` signals that goroutine and waits for it? Should `peer.New` register only H.264 (this changes `peer.New`, used by the chat)?
- **errors-2 (Medium):** `pion/rtp` `codecs.H264Packet` (v1.10.6, `h264_packet.go`) keeps FU-A fragments in a buffer with no size limit until the end bit arrives. A host that never sends the end bit makes the joiner's memory grow until the process is killed. Requirement 3 also does not say that RTP dropped before confirmation must not be depacketized, so fragments from before confirmation could be joined to frames after it. An SPS announcing a huge resolution could make the decoder allocate huge buffers. Should the spec set a maximum frame size (for example 4 MiB; above it the state is dropped and a PLI is sent), a maximum width, height and frame rate checked on the SPS before the `Viewer`, and require that RTP before confirmation is dropped without depacketizing, with a new depacketizer created at confirmation?
- **concurrency-1, logic-3 (Low):** `openIfReady` always runs with `chat.mu` held, on the session loop when the host's `y` is the last confirmation, and on a pion goroutine when the remote confirmation is last. If the "session confirmed" notification is sent from inside `openIfReady` on a channel the loop reads, the host's own `y` can block the loop forever (Ctrl+C no longer works), or the pion goroutine can wait while holding `chat.mu` while the loop waits for `chat.mu` in `chatOpen()`. Should the spec say that `openIfReady` only records the change; that callers send the notification after unlocking (handled directly on the loop path, on a buffered channel with `select` on `ctx.Done()` on the pion path); and that the notification carries `*chat` and the loop starts sharing only if `chat == s.chat && s.chatOpen()`?
- **logic-2 (Low):** After the host answers `y`, `onAnswer` sets `confirmExpired = nil`, so nothing limits how long the joiner can hold back its confirmation. A joiner can keep the connection open for hours and confirm at a moment it chooses, when the host may be away, and the screen is shared at once. Should the host keep a deadline after its `y` until the chat opens (keep `confirmExpired` and refuse in `onConfirmTimeout` when the chat is not open), or ask again? This changes the existing chat flow.
- **errors-4 (Low):** On the joiner, `<detail>` in `screen viewer unavailable: <detail>` can come from a decoder or an external player (its stderr) parsing a stream the host controls, so escape sequences could reach the terminal. Should the spec say that every screen error prints `sanitize`d text with a size limit, that a player's stderr is never passed straight to the terminal, and that each error keeps the fixed prefix documented in `docs/errors/`?
