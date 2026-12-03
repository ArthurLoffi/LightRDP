# 0012: Automatic server certificate

| Field | Value |
|---|---|
| Status | In review |
| Author | ArthurLoffi |
| Created | 2026-12-01 |
| Pull request | https://github.com/ArthurLoffi/LightRDP/pull/21 |

<!--
Status values:
- Draft: still being written, do not implement.
- Approved: ready to be implemented with /implement.
- In review: implemented, pull request open.
- Done: merged. Move the file to specs/done/.
-->

## Goal
Let `lightrdp server` create its own self-signed TLS certificate and private key, so the person running the server does not need to install `openssl` or type the long `openssl req ...` command before serving `wss://` on the network.

## Context
Spec 0006 made TLS mandatory when `--bind` is not a loopback address (`ValidateListenConfig` in `internal/server/listen.go`) and left "a helper command that creates certificates" out of scope. Today the only way to get `--cert` and `--key` is the `openssl` command in `README.md`, `docs/app/getting_started.md` and `docs/app/security/README.md`, and `getting_started.md` lists "Install `openssl` on the server computer" as a requirement. Spec 0011 ships ready-to-run binaries for non-developers, and on Windows `openssl` is usually not installed, so this step is now the biggest barrier to starting a server on the network.

Facts from the current code that shape the design:
- `lightrdp server` has `--bind` (default `127.0.0.1`), `--port`, `--debug`, `--cert` and `--key` (`internal/cli/server_command.go`). The flags fill `server.ListenConfig`.
- `server.Serve` calls `srv.ServeTLS(ln, certFile, keyFile)`, which reads the files from disk. A load failure ends the server with `server stopped err=... tls: ...` (`docs/errors/server_tls_files.md`).
- The client trusts a self-signed certificate only through `--ca <FILE>` (`client.LoadTLSConfig`, `internal/client/run.go`), checks the host name against the certificate's `subjectAltName`, and has no option to skip verification. This does not change: users still copy the public `server.crt` to each client.
- The documented certificate is ECDSA P-256, valid for 365 days, `CN=LightRDP`, `subjectAltName=IP:<SERVER_IP>`. The Go standard library (`crypto/ecdsa`, `crypto/x509`, `encoding/pem`) can produce the same certificate without new dependencies.

## Scope
### In scope
- A new `--auto-cert` flag on `lightrdp server` that creates a self-signed certificate and key in the current working folder when they are missing, and reuses them on later starts.
- A new `--cert-host` flag with the IP address or name the clients use, required with `--auto-cert` when `--bind` is `0.0.0.0` or `::`.
- A certificate profile close to the documented `openssl` command (ECDSA P-256, `CN=LightRDP`), valid for 90 days, with the server address in `subjectAltName`.
- Automatic replacement of a saved pair that no longer fits (expired, wrong address, broken pair), keeping the old files under a backup name and telling the user the clients need the new certificate.
- On Windows, an ACL on the key file limited to the current user.
- A startup message that tells the user which certificate file to copy to the clients, and its SHA-256 fingerprint.
- New errors documented in `docs/errors/`.
- `README.md`, `docs/app/getting_started.md`, `docs/app/security/README.md` and `CHANGELOG.md` updated. The `openssl` command stays documented as the manual alternative.

### Out of scope
- Automatic certificates from a public authority (ACME / Let's Encrypt).
- Sending the certificate to the clients automatically, or trust on first use in the client. The client keeps requiring `--ca` for a self-signed certificate.
- A documented way for a client to check the printed fingerprint (security review network-1, tracked in the backlog).
- Automatic renewal while the server is running.
- Changes to `--cert` and `--key` when the user passes them.
- Changes to the client, signaling protocol, safety code or chat.

## Requirements
1. `--auto-cert` is opt-in. Without it, a non-loopback `--bind` without `--cert`/`--key` keeps failing with `--cert and --key are required when --bind is not a loopback address`.
2. `--auto-cert` together with `--cert` or `--key` is a usage error (exit code 2).
3. `--cert-host <IP|NAME>` sets the address written in `subjectAltName` (as an IP when it is an IP, otherwise as a DNS name). Without it, the `--bind` address is used. It is a usage error when:
   - `--cert-host` is used without `--auto-cert`;
   - `--auto-cert` is used with `--bind` `0.0.0.0`, `::` or empty, without `--cert-host`;
   - the value is not an IP address or a host name, or is `0.0.0.0` or `::`.
4. The files are `server.crt` and `server.key` in the current working folder. If neither exists, the server creates them before listening:
   - Key: ECDSA P-256, PEM (`PRIVATE KEY`, PKCS #8), created with exclusive create so an existing file is never overwritten, mode `0600` on Linux and an ACL limited to the current user on Windows, set when the file is created.
   - Certificate: self-signed, `CN=LightRDP`, random 128-bit serial number, valid from the creation time for 90 days, key usage digital signature, extended key usage server auth, not a CA, PEM (`CERTIFICATE`), mode `0644`.
   - A failure after the key file is created removes the files this call created.
5. If both files exist, are a valid PEM pair whose key matches the certificate, the certificate is valid now, and it covers the certificate address, the server uses them and creates nothing.
6. Otherwise (only one file exists, a file is not valid PEM, the key does not match, the certificate expired or is not yet valid, or it does not cover the address), the server:
   - renames each existing file to `<name>.bak-<YYYYMMDD-HHMMSS>`, never overwriting an existing file;
   - creates a new pair as in requirement 4;
   - logs a warning with the reason, the backup files, and that every client needs the new `server.crt`.
   A file that exists but cannot be read (for example permission denied) stops the server with an error instead.
7. On start with `--auto-cert`, the server logs the absolute path of the certificate, its SHA-256 fingerprint (SHA-256 of the DER certificate, `AA:BB:...`), its expiry date, and that this file (never the key) must be copied to the clients for `--ca`. The private key and its content are never logged.
8. The automatic certificate is served exactly like a certificate given with `--cert`/`--key`: same `/ws` path, same `tls=true` attribute on the listen log line, same minimum TLS version.
9. Loopback `--bind` without any certificate keeps serving plain `ws://` as today.
10. No new signaling message types or fields; no change to the client.
11. Only the Go standard library, plus `golang.org/x/sys/windows` for the Windows ACL. `golang.org/x/sys` is already in `go.mod` as an indirect dependency and becomes direct; no new module is added.

## User experience
Server on the network, without `openssl`:
```bash
lightrdp server --bind 192.168.0.10 --auto-cert
```
First start:
```
level=INFO msg="created TLS certificate" cert=/home/user/lightrdp/server.crt sha256=3F:A1:...:9C expires=2027-03-01
level=INFO msg="copy the certificate (not the key) to every client and pass it with --ca" cert=/home/user/lightrdp/server.crt
level=INFO msg="signaling server listening" addr=192.168.0.10:8080 path=/ws tls=true
```
Later starts print `using TLS certificate` with the same path, fingerprint and expiry, instead of `created TLS certificate`.

When the saved certificate no longer fits:
```
level=WARN msg="replaced TLS certificate: every client needs the new certificate" reason="server.crt expired on 2027-03-01" backup=server.crt.bak-20270302-101500,server.key.bak-20270302-101500
level=INFO msg="created TLS certificate" ...
```

Listening on every interface:
```bash
lightrdp server --bind 0.0.0.0 --auto-cert --cert-host 192.168.0.10
```

Clients, unchanged:
```bash
lightrdp host --id HOST --server wss://192.168.0.10:8080/ws --ca server.crt
lightrdp join HOST --server wss://192.168.0.10:8080/ws --ca server.crt
```

## Technical design
- New file `internal/server/auto_certificate.go`:
  - `LoadOrCreateCertificate(dir, host string, now time.Time) (AutoCertificate, error)`: loads the existing pair, checks it, backs up and replaces it when it does not fit, or creates a new one.
  - `AutoCertificate` holds the cert and key paths, the fingerprint, the expiry date, whether it was created, and the replacement reason and backup files, for the log lines.
  - Writing uses `os.OpenFile` with `O_CREATE|O_EXCL|O_WRONLY`. Backups use `os.Link` then `os.Remove`, so an existing backup is never overwritten.
- `internal/server/key_file_windows.go` / `key_file_other.go`: `createKeyFile(path)` creates the key file with `CREATE_NEW` and a protected DACL with one ACE for the current user already set on Windows (`golang.org/x/sys/windows`), and with `O_CREATE|O_EXCL` and mode `0600` elsewhere.
- `internal/server/listen.go`: `ListenConfig` gets `AutoCert` and `CertHost`. `ValidateListenConfig(cfg ListenConfig)` checks the new rules. `Listen` calls `LoadOrCreateCertificate` with the working folder before `net.Listen`, logs the result, and passes the paths to the unchanged `Serve`.
- `internal/cli/server_command.go`: new flags, help text and example. A certificate error before listening is a runtime error (exit code 1).
- `now` and `dir` are parameters so tests use a temporary folder and fixed times.

## Errors
| Message | Cause | Solution |
|---|---|---|
| Server: `--auto-cert cannot be used with --cert or --key` | Both ways of giving a certificate were used. | Use only one of them. |
| Server: `--cert-host requires --auto-cert` | `--cert-host` was given without `--auto-cert`. | Add `--auto-cert`, or remove `--cert-host`. |
| Server: `--auto-cert requires --cert-host when --bind is 0.0.0.0 or ::` | The server listens on every interface, so the address the clients use is unknown. | Add `--cert-host <SERVER_IP>`. |
| Server: `--cert-host must be an IP address or a host name` | The value is empty, malformed, or `0.0.0.0`/`::`. | Use the IP address or name the clients put in `--server`. |
| `error: auto certificate: read <FILE>: <CAUSE>` / `error: auto certificate: write <FILE>: <CAUSE>` / `error: auto certificate: back up <FILE>: <CAUSE>` | The files in the working folder cannot be read, created or renamed (permissions, read-only disk). | Check the folder permissions, run the server from another folder, or create the files with `openssl` and use `--cert`/`--key`. |

## Breaking changes
None. `--auto-cert` and `--cert-host` are new and opt-in; existing messages and behavior do not change.

## Dependencies
`golang.org/x/sys` (already in `go.mod` as indirect) becomes a direct dependency for the Windows ACL. Approved by the author on 2026-12-01.

## Security review
Reviewers run by the security review (`.claude/commands/security.md`). Keep only the ones that apply: `network` (WebSocket and TLS, client and server), `concurrency` (race conditions), `errors` (exceptional conditions and error messages), `logic` (connection flow and business logic).

| Field | Value |
|---|---|
| Reviewers | network, errors |
| Design review | Done (2026-12-01), 1 finding in Open questions |
| Code review | Passed (2026-12-01), 0 rechecks, 0 findings fixed |

## Acceptance criteria
- [x] A server on a non-loopback `--bind` with `--auto-cert` starts with `tls=true` without `openssl`, using a created certificate valid for 90 days.
- [x] A client with `--ca <created server.crt>` connects over `wss://`; without `--ca` it fails with `certificate signed by unknown authority`.
- [x] A second start reuses the same files and prints the same fingerprint.
- [x] The key file has permissions `0600` on Linux (ACL limited to the current user on Windows) and its content never appears in the logs. (The Windows ACL test only runs on Windows; CI runs on Linux, where it is only compiled.)
- [x] A half pair, a mismatched pair, invalid PEM, an expired or not yet valid certificate and a certificate for another address are backed up without overwriting any file, replaced by a new pair, and logged with a warning.
- [x] `--auto-cert` with `--cert`/`--key`, `--cert-host` without `--auto-cert`, `--auto-cert` on `0.0.0.0`/`::` without `--cert-host`, and an invalid `--cert-host` are usage errors.
- [x] Loopback without a certificate still serves `ws://`; `--cert`/`--key` behave as before.
- [x] Every new error is documented in `docs/errors/` and linked from `docs/errors/README.md` and `docs/app/getting_started.md`.
- [x] `README.md`, `docs/app/getting_started.md`, `docs/app/security/README.md` and `CHANGELOG.md` are updated.

## Test plan
- Automated tests:
  - `internal/server`: creation in an empty temporary folder (files exist, key mode `0600`, PEM types, ECDSA P-256, `CN=LightRDP`, 90-day validity from the given time, server auth usage, not a CA, `subjectAltName` for an IPv4, IPv6 and name host); reuse returns the same fingerprint and does not change the files; half pair, mismatched pair, invalid PEM, expired, not yet valid and wrong address are backed up with their original content and replaced; an existing backup name is never overwritten; an unreadable file returns an error; a write failure leaves no half pair.
  - `internal/server`: `ValidateListenConfig` with every new rule.
  - `internal/server`: `Listen` with `--auto-cert` logs the path, fingerprint and expiry, and never the key.
  - Windows (build only on Linux CI): the key file DACL has one ACE for the current user.
  - `internal/cli`: flag parsing, usage errors, help text.
  - TLS end to end: a server started with the created pair accepts a `wss://` client whose `--ca` is the created certificate, and refuses one without it.
- Manual tests:
  - Linux and Windows: start a server on the LAN without `openssl`, copy `server.crt` to two other machines, host and join, compare the safety code and chat.
  - Restart the server and check the clients still connect with the same `server.crt`.
  - Change `--bind` and check the backup files and the warning.

## Open questions
All answered by the author on 2026-12-01:
- Trigger: a new opt-in `--auto-cert` flag.
- Folder: the current working folder, same as the `openssl` docs.
- `0.0.0.0` / `::`: a new `--cert-host` flag; `--auto-cert` is refused on these addresses without it.
- Certificate that no longer fits: create a new pair, keep the old files under a backup name, and tell the user.
- Windows: an explicit ACL limited to the current user, with `golang.org/x/sys/windows`.
- Validity: 90 days.
- Security review network-1 (how a client checks the fingerprint): out of scope for now; the client keeps using the copied `server.crt`. Tracked in the backlog.
