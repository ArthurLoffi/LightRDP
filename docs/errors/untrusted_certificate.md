# Server certificate not trusted
**Message:** `error: transport: dial wss://<ADDRESS>/ws: ... x509: certificate signed by unknown authority`

## Description
The client does not trust the certificate the server presented, so it did not connect.

## Cause
The server uses a self-signed certificate, or one from a private certificate authority, and the client was started with `--ca` and a different certificate. It can also mean that something on the network is pretending to be the server. Without `--ca`, the client does not show this error for a self-signed certificate: it saves the certificate on the first connection instead (see [Security](../app/security/README.md)).

## Possible solution
- Copy the server's `server.crt` file to this computer and pass it with `--ca server.crt`. See [Security](../app/security/README.md).
- Or leave out `--ca`: the client saves the server certificate on the first connection and shows its fingerprint so you can compare it with the server log.
- Make sure the file is the one the server is using now. If the certificate was created again, copy the new one. A server started with `--auto-cert` logs `replaced TLS certificate` when it created a new one.
- If you already pass the right file and still see this error, do not use that network.

_Documented on: 2026-11-18 (updated 2026-12-08)_
