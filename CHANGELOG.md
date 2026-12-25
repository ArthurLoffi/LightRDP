# Changelog
All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added
- Add `--auto-cert` to `lightrdp server` to create a self-signed certificate (`server.crt`) and key (`server.key`) in the current folder, valid for 90 days, and serve `wss://` with them without `openssl`. Later starts reuse the same files, and the server shows the certificate path, its SHA-256 fingerprint and expiry date. A certificate that expired, no longer matches the address or is damaged is replaced by a new one, and the old files are kept as `.bak-<DATE>-<TIME>` backups.
- Add `--cert-host` to `lightrdp server` to choose the address written in the `--auto-cert` certificate. It is required with `--auto-cert` when `--bind` is `0.0.0.0` or `::`.
- Add trust on first use to `lightrdp host` and `lightrdp join`: without `--ca`, the first connection to a server with a self-signed certificate saves the certificate fingerprint in `known_servers/servers` (in the current folder) and shows it so it can be compared with the server log. Later connections continue only with the same certificate, and ask `Trust the new certificate? [y/N]` when it changed, or `Trust it anyway? [y/N]` when the saved certificate expired or does not match the address. Servers with a certificate from a public authority are recorded as `ca`, and a later untrusted certificate for them also asks (spec 0013).
- Show the certificate path, SHA-256 fingerprint and expiry date when `lightrdp server` starts with `--cert` and `--key` (spec 0013).
- Add screen sharing on Linux: after both people confirm the safety code, the host picks a screen in the system screen picker and the client sees it live in a `LightRDP - <HOST_ID>` window, at up to 30 frames per second and about 2 Mbit/s, while the chat keeps working. The host shows `Sharing your screen with "<ID>".`, the client shows `Showing the screen of "<HOST_ID>".`, and both show `Screen sharing stopped.` when the session ends. The picture only travels directly between the two computers and recovers by itself after packet loss (spec 0014).
- Add the errors `screen capture unavailable: <detail>`, `screen encoder failed: <detail>` and `screen viewer unavailable: <detail>` (spec 0014).
- Add screen sharing on Windows (64-bit, Windows 10 version 1903 or later): after both people confirm the safety code, the Windows host picks a screen in the Windows screen picker and the client sees it live in a `LightRDP - <HOST_ID>` window, with the mouse pointer. Windows and Linux computers can share with each other in both directions. While the host's screen is locked, or an administrator prompt is open on the dimmed desktop (the default User Account Control setting), the client sees a black picture until the host returns to the desktop (spec 0015).
- Add the error details `no interactive desktop`, `cannot capture the screen`, `the screen capture stopped` and `no picture from the screen capture` to `screen capture unavailable`, `no H.264 encoder` to `screen encoder failed`, and `no interactive desktop`, `no H.264 decoder` and `cannot decode the picture` to `screen viewer unavailable` (spec 0015).

### Changed
- **BREAKING:** Without `--ca`, `lightrdp host` and `lightrdp join` no longer fail with `x509: certificate signed by unknown authority` on a server with a self-signed certificate: they save and check the certificate as described above. Every `wss://` connection without `--ca`, also to servers with a certificate from a public authority, now uses `known_servers/servers` in the current folder and stops with a `known servers:` error if it cannot be read or written. Pass `--ca` to keep the previous behavior (spec 0013).
- **BREAKING:** On Linux, accepting a request on the host now also shares the host's screen, and the host is asked `Accept "<ID>" and share your screen with this code? [y/N]` instead of `Accept "<ID>" with this code? [y/N]`. `lightrdp host --help` says so (spec 0014).
- **BREAKING:** On Linux, `lightrdp host` refuses to start with `screen capture unavailable: <detail>` without a desktop session, the screen capture portal or PipeWire, and `lightrdp join` refuses to start with `screen viewer unavailable: <detail>` without a desktop session. LightRDP on Linux now needs the OpenH264 library (spec 0014).
- **BREAKING:** Closing the screen window on the client, cancelling the screen picker on the host, or any screen capture, encoding or display failure now ends the whole session, chat included (spec 0014).
- **BREAKING:** The host now refuses a request with `timed out waiting for host` when both people have not answered `y` within 60 seconds of the request, even after the host answered `y`. Before, the 60 seconds stopped counting once the host answered (spec 0014).
- When one computer ends the session with `Ctrl+C` or by closing the screen window, the other one now shows `Session ended by the other computer.` and stops right away instead of after about 30 seconds (spec 0014).
- **BREAKING:** On Windows, accepting a request on the host now also shares the host's screen, and the host is asked `Accept "<ID>" and share your screen with this code? [y/N]` instead of `Accept "<ID>" with this code? [y/N]` (spec 0015).
- **BREAKING:** On Windows, `lightrdp host` and `lightrdp join` refuse to start without a signed-in desktop (for example as a service or over SSH), and on Windows "N" and "KN" editions without the Media Feature Pack. Closing the screen picker or the screen window, or a screen capture, encoding or display failure, now ends the whole session, chat included, like on Linux (spec 0015).
- A Windows client now shows the screen of a Linux host; before, only the chat opened (spec 0015).
- The client now refuses a picture larger than 7680 x 4320 pixels with `screen viewer unavailable: unsupported picture size` as soon as the host announces it, before decoding it (spec 0015).

## [0.0.1] - 2026-11-29
Git tag: `v0.0.1`.

### Added
- Add the `lightrdp` binary with the `server`, `host`, `join HOST_ID`, `version` and `completion` commands. Every command has `--help` with a description, its flags and defaults, and examples, and `lightrdp version` prints `lightrdp v0.0.1` (spec 0008).
- Print `Error: ...` followed by the command usage and exit with code 2 on usage errors (unknown command, unknown flag, wrong argument count). Runtime errors keep exit code 1 (spec 0008).
- Add `-cert` and `-key` to `cmd/server` to serve the signaling server over TLS (`wss://`) on the same `/ws` path. The listen log line has a `tls` attribute (spec 0006).
- Add `wss://` support to `cmd/client`, with certificate verification against the system roots plus the certificates given by the new `-ca` flag. Verification can never be skipped (spec 0006).
- Add a mandatory safety code: after the peer connection is `connected`, both clients show a 6-digit code (`NNN NNN`) derived from the two DTLS certificate fingerprints, and the chat opens only after both users confirm it with `y` (spec 0006).
- Add host access approval: the host is asked `Accept? [y/N]` for each connection request, and nothing is negotiated before it accepts. Requests are refused on any other answer (`refused by host`) or after 60 seconds without an answer (`timed out waiting for host`), and requests that arrive while the host is deciding get `host busy`. Answers typed before the prompt, or less than 1 second after it, are ignored so a late answer cannot accept a different requester (spec 0004).
- Add the signaling server (`cmd/server`), which registers clients by ID and relays offers, answers and ICE candidates over WebSocket.
- Add the client (`cmd/client`) with the `-mode host|join`, `-id`, `-peer` and `-server` flags.
- Send ICE candidates as soon as they are found (trickle ICE).
- Add the errors `safety code commitment mismatch` and `safety code handshake failed: <detail>`. The joiner exits with `safety code handshake failed: timed out` when the safety code exchange does not finish 60 seconds after `connected` (spec 0009).
- Add downloadable `lightrdp` releases for Windows and Linux (64-bit) on the GitHub Releases page: a `.zip` for Windows, a `.tar.gz`, `.deb` and `.rpm` for Linux, and `checksums.txt` with the SHA-256 of each file. Release builds print their release tag in `lightrdp version` (spec 0011).

### Changed
- **BREAKING:** Replace `go run ./cmd/server` and `go run ./cmd/client` with `go run ./cmd/lightrdp server|host|join`, and remove `cmd/client` and `cmd/server` (spec 0008).
- **BREAKING:** Replace `-mode host` with `lightrdp host` and `-mode join -peer HOST` with `lightrdp join HOST`, and remove `-mode` and `-peer` (spec 0008).
- **BREAKING:** Require two dashes for long flags: `--bind`, `--port`, `--cert`, `--key`, `--debug`, `--server`, `--ca` and `--id`. Single-dash long flags are refused as unknown flags, and defaults are unchanged (spec 0008).
- **BREAKING:** Replace the client usage messages `usage: client -mode host|join ...` and `-peer is required with -mode join` with cobra usage errors, and use the new flag names in the TLS and CA messages: `--cert and --key must be used together`, `--cert and --key are required when --bind is not a loopback address` and `error: --ca: <reason>` (spec 0008).
- **BREAKING:** Refuse to start `cmd/server` when `-bind` is not a loopback address and `-cert`/`-key` are not set, or when only one of them is set (spec 0006).
- **BREAKING:** Refuse `ws://` in `cmd/client` to any address that is not loopback; use `wss://` (spec 0006).
- **BREAKING:** Merge host approval with the safety code: the host prints `Connection request from "<ID>"`, connects, and then asks `Accept "<ID>" with this code? [y/N]`, and the joiner asks `Same code on the host? [y/N]`. A refusal on the joiner sends `reject` with `safety code not confirmed`, and the 60-second timeout covers negotiation and the host answer. The requester now gets the host's ICE candidates and a DTLS connection before the host decides, but no chat data passes before both users confirm (spec 0006).
- Let the joiner accept `reject` from the host until the chat opens, even after `connected`. On the host, a refusal from the joiner, a peer connection that fails before the chat opens, or an invalid offer, answer or candidate from the requester before the chat opens ends that attempt, and the host keeps waiting for new requests (spec 0006).
- Forward only the chat lines typed after the chat opens (spec 0006).
- **BREAKING:** Replace the `-addr` flag of `cmd/server` with `-bind` (default `127.0.0.1`) and `-port` (default `8080`). The server now listens only on the local machine by default; use `-bind <SERVER_IP>` or `-bind 0.0.0.0` to accept connections from the network.
- Translate every client message, server log line, flag description and error text to English (spec 0005).
- **BREAKING:** Accept a connection on the host only with `y` or `Y` (`Accept? [y/N]`); `s` now refuses it. The texts inside `reject` and `error` payloads are now in English, so scripts or log filters that match the old Portuguese text must be updated (spec 0005).
- Stop accepting connections automatically on the host (spec 0004).
- Remove the need to copy and paste the offer and answer by hand.
- **BREAKING:** Derive the safety code from the two DTLS fingerprints and a random nonce from each client, and show it after the nonce exchange instead of right after `connected`. Clients from before this change cannot connect to clients with it (spec 0009).
- Ignore `lightrdp:safety-code-confirmed` until the nonce exchange is done (spec 0009).

### Security
- Allow encrypting signaling traffic with TLS, and refuse unencrypted connections to other machines (spec 0006).
- Let users detect, with the safety code, a DTLS fingerprint swapped in the SDP by a network attacker or a compromised signaling server (spec 0006).
- Relay only `connect`, `offer`, `answer`, `candidate` and `reject` messages on the signaling server, so a client can no longer send fake server errors to another client.
- Remove control characters and escape sequences from received chat messages before they are printed.
- Prevent a man in the middle from matching the safety code by searching for DTLS certificates until the codes on the two computers collide. Before the code is shown, the clients exchange random nonces with `lightrdp:commit:`, `lightrdp:nonce:` and `lightrdp:reveal:`, and the host checks the revealed nonce against the commitment (spec 0009).
