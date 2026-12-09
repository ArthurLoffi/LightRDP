# Server certificate changed
**Messages:**
- `WARNING: the certificate of the server <ADDRESS> changed.` followed by `Trust the new certificate? [y/N]`
- `error: server certificate for <ADDRESS> changed: saved sha256=<OLD>, received sha256=<NEW>` (the client runs from a script, so it cannot ask)
- `error: server certificate for <ADDRESS> changed: saved a certificate from a trusted authority, received sha256=<NEW>` (the same, for a server that had a certificate from a public authority)
- `error: transport: dial wss://<ADDRESS>/ws: ... server certificate for <ADDRESS> changed: saved sha256=<OLD>, received sha256=<NEW>` (the server sent another certificate while the client was connecting)

## Description
This computer saved the certificate of this server on an earlier connection, in `known_servers/servers`, and the server now sent a different one. For a server recorded as `ca` (it had a certificate from a public certificate authority), the server now sent a certificate this computer does not trust. The client does not connect unless you trust the new certificate.

## Cause
- The server created a new certificate. A server started with `--auto-cert` does this every 90 days, when its address changes, or when `server.crt` or `server.key` was deleted, and logs `replaced TLS certificate`.
- The server moved from a public certificate to a self-signed one.
- Or something on the network is pretending to be the server.

## Possible solution
- Ask the person who runs the server whether the certificate was replaced, and compare the `Received SHA-256` with the `sha256=` the server shows when it starts.
- If they are the same, run the client from a terminal and answer `y`. The new certificate replaces the old one in `known_servers/servers`.
- If they are different, or nobody replaced the certificate, answer `n` and do not use that network.
- Instead, you can copy the server's `server.crt` and pass it with `--ca server.crt`. See [Security](../app/security/README.md).

_Documented on: 2026-12-08_
