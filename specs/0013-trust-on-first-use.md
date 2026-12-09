# 0013: Trust on first use of the server certificate

| Field | Value |
|---|---|
| Status | In review |
| Author | ArthurLoffi |
| Created | 2026-12-05 |
| Pull request | https://github.com/ArthurLoffi/LightRDP/pull/25 |

<!--
Status values:
- Draft: still being written, do not implement.
- Approved: ready to be implemented with /implement.
- In review: implemented, pull request open.
- Done: merged. Move the file to specs/done/.
-->

## Goal
Let `lightrdp host` and `lightrdp join` connect to a `wss://` server with a self-signed certificate without copying `server.crt` first: on the first connection the client saves the fingerprint (pin) of the certificate the server sent and shows it so the user can check it. Later connections to the same server only continue without a question when the server presents the same certificate.

## Context
Spec 0012 (`--auto-cert`) removed the need for `openssl` on the server, but every client still needs a copy of `server.crt` passed with `--ca` (`client.LoadTLSConfig`, `internal/client/run.go`). Copying the file to each machine (USB drive, chat, e-mail) is now the biggest step left before a first connection. Spec 0012 left "sending the certificate to the clients automatically, or trust on first use in the client" out of scope, and its security review finding network-1 ("a documented way for a client to check the printed fingerprint") was moved to the backlog. This spec covers both.

Facts from the current code that shape the design:
- The server already sends its certificate to the client in the TLS handshake. No new signaling message is needed to "send" it: the client only has to read it from the handshake.
- `transport.Dial` builds an `http.Transport` with the `*tls.Config` from `LoadTLSConfig`, which verifies against the system roots plus the `--ca` file, with `MinVersion` TLS 1.2. A self-signed certificate without `--ca` fails with `x509: certificate signed by unknown authority` (`docs/errors/untrusted_certificate.md`).
- `README.md` and `docs/app/security/README.md` state that "the client always checks the certificate; there is no option to skip the check".
- The server started with `--auto-cert` logs the certificate's SHA-256 fingerprint as `AA:BB:...` (SHA-256 of the DER certificate, `server.CertificateFingerprint`). A server started with `--cert`/`--key` logs no fingerprint.
- `--auto-cert` creates a new certificate and a new key every 90 days, or when `--bind`/`--cert-host` changes, and logs `replaced TLS certificate: every client needs the new certificate`.
- `x509.Certificate.Verify` checks the validity period and the name before it builds the chain, so an expired or name-mismatched self-signed certificate fails with `x509.CertificateInvalidError` or `x509.HostnameError`, not `x509.UnknownAuthorityError`.
- `client.stdinLines()` is the only reader of `os.Stdin`; the existing prompts ignore lines read before the question and within `hostAnswerGrace` (1 second), and accept only `y`/`Y` (`isAcceptAnswer`).
- `ws://` is only accepted for loopback addresses (`transport.checkSecureURL`); this does not change.
- The safety code still protects the peer-to-peer connection end to end, even if the server connection is intercepted.

## Scope
### In scope
- Trust on first use (TOFU) in `lightrdp host` and `lightrdp join`, active by default when `--ca` is not given, for `wss://` servers whose certificate is not trusted by the system roots.
- On the first connection to a server: save the pin and show the server address and the SHA-256 fingerprint, in the same format the server logs, with a warning to check it.
- A prompt when a known server presents a different certificate, or the pinned certificate expired or does not match the address.
- A known servers file `known_servers/servers` in the folder where the client runs, ignored by git.
- `lightrdp server --cert/--key` logs the certificate's path, SHA-256 fingerprint and expiry date, like `--auto-cert`.
- New errors documented in `docs/errors/`, and the existing certificate error pages updated.
- `README.md`, `docs/app/getting_started.md`, `docs/app/security/README.md` and `CHANGELOG.md` updated. `--ca` stays documented as the way to trust a certificate without TOFU.

### Out of scope
- Any change to the signaling protocol, the safety code or the chat.
- Skipping certificate verification without a pin.
- Automatic certificates from a public authority (ACME / Let's Encrypt).
- Sending a new certificate to clients that already pinned the old one (rotation by the server).
- TOFU for `ws://` (loopback only, no TLS).
- Two clients writing the known servers file at the same time (security review concurrency-1, decided by the author on 2026-12-08 to handle in another pull request).

## Requirements
1. Without `--ca`, the client first dials exactly as today (system roots). A certificate that passes this verification is accepted as today, and the client records the address as `<address> ca` in the known servers file (replacing a pin for that address, if any) when it is not already recorded so. Loopback `ws://` records nothing.
2. TOFU starts only when that dial fails with a certificate verification error whose cause is `x509.UnknownAuthorityError`, `x509.CertificateInvalidError` with reason `x509.Expired` (expired or not yet valid), or `x509.HostnameError`. Any other error fails exactly as today. The decision never depends on the text of an error. Whether the certificate is expired or not valid for the address is then worked out from the leaf certificate itself (its validity dates and `VerifyHostname` with the `--server` host), the same way on every operating system.
2a. A certificate that is not valid for the address, for an address with no entry in the file, fails with the existing `x509` name error and writes nothing.
2b. An address recorded as `ca`: any certificate that reaches TOFU is handled like a changed certificate (requirement 8): the client shows the received fingerprint, says that the server had a certificate from a trusted authority before, and asks `Trust the new certificate? [y/N]`. After `y` the fingerprint replaces the `ca` entry.
3. The pin is the SHA-256 of the DER leaf certificate the server sent, formatted `AA:BB:...` (same as the server log).
4. The pin is keyed by the server address in `--server`, normalized as lowercase host plus port (default port `443` for `wss://`), written with `net.JoinHostPort` (`[::1]:443` for IPv6). The same server reached by IP and by name has two entries.
5. No entry for the address (and the certificate matches the address): the client saves the pin, prints the address, the fingerprint and a warning to compare it with the sha256 shown by the server, and connects. There is no question.
6. A pin equal to the received fingerprint, and the first dial failed only with `x509.UnknownAuthorityError`: the client connects without printing anything.
7. A pin equal to the received fingerprint, and the certificate is expired, not yet valid, or not valid for the address: the client shows the reason and the fingerprint and asks `Trust it anyway? [y/N]`. After `y` it connects and keeps the pin.
8. A pin different from the received fingerprint: the client shows both fingerprints and a warning that someone may be pretending to be the server, and asks `Trust the new certificate? [y/N]`. After `y` it replaces the pin and connects. Any other answer keeps the pin.
9. Prompts:
   - read the answer from `stdinLines()`, the single stdin reader;
   - ignore lines read before the question, and print `Answer ignored: too fast.` for lines read less than 1 second after it, like the existing prompts;
   - accept only `y` or `Y` after trimming spaces (`isAcceptAnswer`);
   - any other answer, end of input, or an interrupt (Ctrl+C) stops the client with `server certificate not trusted by the user` and changes nothing;
   - when standard input is not a terminal, no question is asked and the client stops with the error that describes the problem (certificate changed, expired or wrong name), changing nothing.
10. After the decision, the client dials again with a configuration that accepts only a leaf certificate whose SHA-256 equals the trusted fingerprint (TLS 1.2 or later). Any other certificate stops the client with the "changed" error. No signaling message is sent before the certificate is accepted.
11. With `--ca`, the behavior is unchanged and the known servers file is neither read nor written.
12. The known servers file:
    - is `known_servers/servers`, relative to the current working folder; `known_servers/` is in `.gitignore`;
    - has one line per server: `<address> sha256 <FINGERPRINT>`, where the fingerprint is 32 uppercase hex pairs separated by `:`, or `<address> ca` for a server whose certificate passed the system verification; blank lines and a trailing `\r` are ignored;
    - a line that cannot be parsed, or a second line for the same address, stops the client with an error; the file is never rewritten silently;
    - is created with mode `0600` (folder `0700`) on Linux, and an ACL limited to the current user on Windows, reusing the approach of `internal/server/key_file_windows.go`;
    - is updated by writing a new file with the same restrictions in the same folder and renaming it over the old one, so a crash never leaves a half-written file; the temporary file is removed on every failure;
    - if saving fails, the client stops with the `known servers: write` error before it dials again.
13. `lightrdp server --cert <FILE> --key <FILE>` logs `using TLS certificate` with the certificate path, its SHA-256 fingerprint and its expiry date. If the file cannot be read or parsed, nothing more is logged and the server fails as today.
14. No fingerprint, pin or prompt answer is sent to the server.
15. Loopback `ws://` keeps working as today, without the known servers file.
16. Only the Go standard library, plus `golang.org/x/sys` (already a direct dependency) for the Windows ACL.

## User experience
Server, unchanged:
```bash
lightrdp server --bind 192.168.0.10 --auto-cert
```
```
level=INFO msg="created TLS certificate" cert=/home/user/lightrdp/server.crt sha256=3F:A1:...:9C expires=2027-03-08
```
With your own certificate, the server now also shows it:
```
level=INFO msg="using TLS certificate" cert=server.crt sha256=3F:A1:...:9C expires=2027-12-08
```

Client, first connection, without `--ca`:
```bash
lightrdp join HOST --server wss://192.168.0.10:8080/ws
```
```
New server 192.168.0.10:8080: saved its certificate in known_servers/servers
SHA-256: 3F:A1:...:9C
Check that the server shows the same sha256. If it does not, delete that line from known_servers/servers and do not use this network.
Connected to server as "k3T9aZ"
```

Later connections print nothing new. If the certificate changed:
```
WARNING: the certificate of the server 192.168.0.10:8080 changed.
Saved SHA-256:    3F:A1:...:9C
Received SHA-256: 7B:02:...:E4
If the server did not create a new certificate, someone on the network may be pretending to be the server.
Trust the new certificate? [y/N]
```
If the pinned certificate expired:
```
WARNING: the certificate of the server 192.168.0.10:8080 expired or is not valid yet.
SHA-256: 3F:A1:...:9C
Trust it anyway? [y/N]
```

`--ca server.crt` keeps working as before.

## Technical design
- New package `internal/fingerprint`: `Of(der []byte) string`, used by the server (replaces `server.CertificateFingerprint`) and the client.
- New package `internal/privatefile`: `Create(path)` creates a new file readable only by the current user (the current `createKeyFile` of `internal/server`, moved), used by `--auto-cert` and the known servers file.
- New file `internal/client/known_servers.go`: `LoadKnownServers(path)`, `Find(address)`, `Save(address, fingerprint)` (temporary file from `privatefile.Create` and `os.Rename`), and the address normalization.
- New file `internal/client/server_trust.go`: dial with the existing config and record `ca` on success; on a certificate verification error from requirement 2, read the leaf from `tls.CertificateVerificationError.UnverifiedCertificates`, work out the problem from the leaf, apply requirements 2a to 9, then dial again with a pinned `tls.Config` (`InsecureSkipVerify` together with a `VerifyConnection` that compares the leaf fingerprint). The prompt never runs inside the TLS handshake.
- `internal/client/run.go`: `Run` gets the known servers file (empty with `--ca`), starts `stdinLines()` before dialing, and passes the same lines to the session.
- `internal/cli`: `ConnectFunc` gets the known servers file; `clientFlags.connect` passes `known_servers/servers` without `--ca` and an empty value with `--ca`.
- `internal/server/listen.go`: logs the `--cert` certificate fingerprint and expiry.
- `.gitignore`: `known_servers/`.
- The file path, the prompt input and output, the clock and the terminal check are parameters, so tests use a temporary folder and fake input.

## Errors
| Message | Cause | Solution |
|---|---|---|
| `error: server certificate for <ADDRESS> changed: saved sha256=<OLD>, received sha256=<NEW>` or `error: server certificate for <ADDRESS> changed: saved a certificate from a trusted authority, received sha256=<NEW>` (from a script), or `error: transport: dial <URL>: ... server certificate for <ADDRESS> changed: ...` (the server changed its certificate between the two connections) | A known server presented a different certificate: the server created a new certificate, or something on the network is pretending to be the server. | Ask the person who runs the server whether the certificate was replaced and compare the new sha256 with the server log. Then run the client from a terminal and answer `y`. Otherwise do not use that network. |
| `error: server certificate for <ADDRESS> expired or is not valid yet` / `error: server certificate for <ADDRESS> is not valid for this address` | From a script, the pinned certificate expired, or does not match the address in `--server`. | Restart the server so it creates a new certificate, use the address written in the certificate, or run the client from a terminal and answer `y`. |
| `error: server certificate not trusted by the user` | The user answered anything other than `y`, input ended, or Ctrl+C was pressed at a certificate question. | Run the client again and answer `y` only after checking the fingerprint with the server log, or use `--ca server.crt`. |
| `error: known servers: read <FILE>: <CAUSE>` / `error: known servers: write <FILE>: <CAUSE>` | The file or its folder cannot be read or written (permissions, read-only disk). | Check the permissions of the folder, run the client from another folder, or use `--ca server.crt`. |
| `error: known servers: <FILE> line <N>: invalid entry` | The file was edited by hand or damaged, or has two lines for the same address. | Fix or delete that line. |

## Breaking changes
- **BREAKING (approved by the author on 2026-12-08):** without `--ca`, a client that connects to a server with a self-signed certificate no longer fails with `x509: certificate signed by unknown authority`. It saves the certificate on the first connection and checks it on the next ones. The documented statement "there is no option to skip the check" changes accordingly.
- **BREAKING (follows from the code review decision on 2026-12-08):** without `--ca`, every `wss://` connection, also to a server with a certificate from a public authority, reads and may write `known_servers/servers` in the current folder. A folder that cannot be written, or an invalid line in that file, now stops the client with a `known servers:` error.

## Dependencies
None. `golang.org/x/sys` is already a direct dependency.

## Security review
Reviewers run by the security review (`.claude/commands/security.md`). Keep only the ones that apply: `network` (WebSocket and TLS, client and server), `concurrency` (race conditions), `errors` (exceptional conditions and error messages), `logic` (connection flow and business logic).

| Field | Value |
|---|---|
| Reviewers | network, concurrency, errors, logic |
| Design review | Done (2026-12-05), 4 findings in Open questions |
| Code review | Passed (2026-12-08), 1 recheck, 1 finding fixed |

Code review decisions by the author (2026-12-08): network-1 (a server with a publicly trusted certificate was never pinned) is fixed with option (a), recording `<address> ca`; a certificate for another name with no entry fails as today; expired and wrong name are worked out from the certificate on every operating system.

## Acceptance criteria
- [x] A client without `--ca` connecting to a server started with `--auto-cert` saves the pin, shows the address and the same sha256 the server logged, and connects without a question.
- [x] A second connection to the same server prints nothing new and connects.
- [x] After the server certificate is replaced, the client shows both fingerprints and asks; `y` replaces the pin and connects; any other answer, end of input, Ctrl+C or a non-terminal input stops the client and keeps the old pin; no signaling message is sent before the certificate is accepted.
- [x] A pinned certificate that expired or does not match the address asks `Trust it anyway? [y/N]`.
- [x] A line typed before a question, or less than 1 second after it, does not answer it.
- [x] `--ca server.crt` behaves as before; certificates from public authorities are accepted as before, and a server with a publicly trusted certificate is recorded as `ca`, and a later untrusted certificate for that address asks `Trust the new certificate? [y/N]` (and fails from a script); a certificate for another name with no entry fails with the existing name error and writes nothing.
- [x] Expired or wrong-name certificates are detected from the certificate itself, so requirement 7 holds when the system verifier reports them as an unknown authority.
- [x] The known servers file has mode `0600` on Linux (ACL limited to the current user on Windows), is never left half-written, and `known_servers/` is in `.gitignore`. (The Windows ACL test only runs on Windows; CI runs on Linux, where it is only compiled.)
- [x] `lightrdp server --cert/--key` logs the certificate sha256 and expiry.
- [x] Loopback `ws://` works as before.
- [x] Every new error is documented in `docs/errors/` and linked from `docs/errors/README.md` and `docs/app/getting_started.md`; `untrusted_certificate.md`, `certificate_expired.md` and `certificate_name_mismatch.md` are updated.
- [x] `README.md`, `docs/app/getting_started.md`, `docs/app/security/README.md` and `CHANGELOG.md` are updated.

## Test plan
- Automated tests:
  - `internal/client`: known servers load, find, save, address normalization (default port, case, IPv6), invalid lines, duplicate address, blank lines and `\r`, unreadable file, file mode `0600`, replace by rename, no temporary file left after a failed write.
  - `internal/client`: TLS end to end with self-signed test servers: first use saves the pin and connects; a matching pin connects silently; a different certificate asks, `y` replaces the pin, `n`, closed input, a cancelled context and a non-terminal input keep it; an expired pinned certificate asks; `--ca` ignores the file; a certificate for another name (signed by a trusted CA or self-signed), reached by IP, with no entry fails with the name error and writes nothing, and with a pin is checked against it; a server with a trusted certificate is recorded as `ca` and a later self-signed certificate asks or fails from a script; a pinned certificate reported as an unknown authority but expired by the clock still asks; the second dial fails with the "changed" error if the server presents another certificate.
  - `internal/client`: a line read before the question or within the grace period does not answer it; `y\r\n` is accepted and `yes` refused.
  - `internal/server`: `Listen` with `--cert/--key` logs the sha256 and expiry.
  - `internal/cli`: the known servers file is passed without `--ca` and empty with `--ca`.
  - Windows (build only on Linux CI): the file DACL has one ACE for the current user.
- Manual tests:
  - Linux and Windows: start a server with `--auto-cert`, connect a host and a joiner without `--ca`, compare the fingerprint with the server log, then the safety code, and chat.
  - Restart the client: nothing new is printed.
  - Delete `server.crt`/`server.key` on the server and restart it: the client asks about the new certificate.

## Open questions
All answered by the author (2026-12-05 in the list below, and 2026-12-08: the known servers file is `known_servers/servers` in the current folder; a pinned certificate that does not match the address, or a first certificate that is expired, is handled like the other cases; spec approved).

1. Activation: should TOFU be the default when `--ca` is not given (breaking change, see "Breaking changes"), or opt-in with a new flag, for example `--trust-on-first-use`? TOFU is default when the flag --ca is not given.
2. Prompt: should the first use always ask `[y/N]` (as written), or trust and save silently and only print the fingerprint? Only print the fingerprint and warn the user to check the cert.
3. Pin: the certificate fingerprint (matches the server log, but changes every 90 days with `--auto-cert`) or the public key fingerprint (survives a renewal only if the key is kept, which `--auto-cert` does not do today)? The certificate fingerprint.
4. Certificate changed: how does the user replace a pin? Edit the file by hand, a flag such as `--forget-server`, a new command such as `lightrdp known-servers remove <ADDRESS>`, or a prompt that accepts the new certificate after a strong warning? A prompt to show the server has a new cert and only accept the new cert with the confirmation of the user.
5. With a pin, should the client still refuse an expired certificate or one whose `subjectAltName` does not match the address? In the question above I answer what should be done when a certificate is expired, the user should not refuse automatically
6. With `--ca`, should the known servers file be ignored completely (as written), or also used when the `--ca` verification fails? Ignore completely the knowed servers
7. Should `lightrdp server --cert/--key` also log the certificate's sha256, so users of a manual certificate can compare it on first use? Yes
8. Location: is `os.UserConfigDir()/lightrdp/known_servers` right, or should the file be in the current folder like `server.crt`, or configurable with a flag? Use the a new folder known_servers, and remember to add the folder to .gitignore, to when I am testing the application

Security design review (2026-12-05):

9. **network-1 (High): which name does the TLS check verify when `--server` is an IP address?** With `InsecureSkipVerify` and a `VerifyConnection` that passes `cs.ServerName` as the name, the name check is skipped for IP addresses: on the client, `ConnectionState.ServerName` is `""` for an IP (`crypto/tls/handshake_client.go:78`), and `x509.Certificate.Verify` skips the name check when `DNSName` is empty (`crypto/x509/verify.go:597`). Scenario: the client uses `wss://192.168.0.10:8080/ws`; a network attacker presents any publicly trusted certificate for any name; it passes "the existing verification" and Requirement 1 accepts it before the pin is looked at, so the signaling connection is intercepted silently, even for a pinned address (reproduced with a test program). Suggested fix: either check the name taken from the `--server` URL host (brackets removed), never `cs.ServerName`, with `PeerCertificates[1:]` as intermediates; or, safer, dial first with today's `tls.Config` unchanged and, only on `x509.UnknownAuthorityError`, dial again with a pin-only config that accepts the leaf only if its SHA-256 equals the saved pin or the fingerprint the user just confirmed. The same rule should settle how Requirements 1 and 6 apply when a pinned address presents a certificate trusted by the roots, and whether expired or name-mismatched self-signed certificates (which fail with `CertificateInvalidError`/`HostnameError`, not `UnknownAuthorityError`) reach TOFU (open question 5). Test: a TLS server on `127.0.0.1` with a certificate for `attacker.example` signed by a test CA in the roots must fail with a name error, with and without a pin, showing no prompt and writing no pin. Do you accept this fix, and which of the two options? yes, use the last option
10. **network-3 (Medium): what can the user compare the fingerprint with on first use?** A network attacker answers the first handshake with its own self-signed certificate. With `--cert`/`--key` the server logs no sha256, so the user has nothing to compare and answers `y`; the attacker's certificate is pinned and the attacker can read and change signaling from then on. "Trust silently" (open question 2) would remove even the prompt, and the "changed" error every 90 days with `--auto-cert` teaches users to replace pins without checking. The safety code still protects the peer-to-peer connection, but the `wss://` promise in `docs/app/security/README.md` no longer holds on a first connection. Suggested fix: answer open question 7 with yes (the server logs `sha256=` for `--cert`/`--key`, which changes the server and the "Out of scope" line), keep the `[y/N]` prompt (open question 2), prefer opt-in TOFU (open question 1), and add the first-use risk to "Things to know" in `docs/app/security/README.md`. Test: a server with `--cert`/`--key` logs a `sha256=` equal to `CertificateFingerprint` of its certificate; with no pin and a non-terminal prompt source, the client fails and writes nothing. Do you accept these answers? no
11. **concurrency-2 (Low): how does the prompt handle Ctrl+C, type-ahead and the answer text?** `Run` installs `signal.NotifyContext` before `transport.Dial` (`internal/client/run.go:43`), so Ctrl+C only cancels `ctx`, and a blocking `os.Stdin` read hangs until Enter, against Requirement 4. A `y` already in the terminal buffer (pasted lines, typing during a slow dial) would answer before the user sees the fingerprint and pin an attacker's certificate; the existing prompts block this with `promptedAt`/`answerGrace` (`internal/client/session.go`). Answer parsing is not tied to `isAcceptAnswer` (`y\r\n` on Windows, `yes`), and the spec does not say what happens if saving the pin fails after `y`. Suggested fix: read the answer from `stdinLines()` (the single stdin reader, `internal/client/chat.go`) with a `select` on `ctx.Done()`; an interrupt or closed input gives `server certificate not trusted by the user`; ignore lines read before the prompt plus the grace period; reuse `isAcceptAnswer`; stop with `known servers: write <FILE>: <CAUSE>` before the second dial if saving fails. Test: a fake line channel that never sends plus a cancelled `ctx` returns "not trusted" quickly and creates no file; a `y` read before the prompt saves no pin; `y\r\n` is accepted and `yes\n` refused; a read-only config folder gives the write error and no second dial. Do you accept this fix? yes
12. **concurrency-1 (Low): should two clients writing `known_servers` at the same time be safe?** Temp file plus rename makes each write all-or-nothing but does not prevent lost updates: processes A and B both load an empty file, both get `y`, A renames `{S1}`, B renames `{S2}` over it, and S1's pin is lost, so the next connection to S1 is a new first use instead of a "changed" error. For the same address with two fingerprints, the last rename silently replaces the first pin, against Requirement 6. A temp file not created with `0600`/ACL gives the final file those permissions, temp files can be left on failure, and on Windows the rename can fail while another client has the file open. The planned goroutine test would pass while the process-level bug stays. Suggested fix: do the read-change-write in `Add` under a cross-process lock (a lock file with `O_CREATE|O_EXCL`, or `Flock`/`LockFileEx` from `golang.org/x/sys`, already a dependency); under the lock, re-read, merge, refuse a different pin for an address already present, `os.CreateTemp` in the same folder with the restricted mode/ACL from creation, `Sync`, `Rename`, and remove the temp file on every error. Alternative: drop the promise from Requirement 9 and the acceptance criteria. Test: two or more subprocesses (`os/exec`) behind a barrier, each adding a different address, leave every entry and no temp file; the same address with different fingerprints gives exactly one success; the temp file has mode `0600` before the rename. Which option do you choose? do not do this in this pr
