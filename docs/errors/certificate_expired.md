# Server certificate expired or not yet valid
**Message:** `error: transport: dial wss://<ADDRESS>/ws: ... x509: certificate has expired or is not yet valid`

## Description
The client did not connect because the server's certificate is outside its validity period. This message only appears with `--ca`. Without `--ca`, an expired certificate is handled by the known servers file: see [Saved server certificate expired or for another address](server_certificate_not_valid.md).

## Cause
- The certificate expired. A certificate created with `--auto-cert` is valid for 90 days. The server does not replace it while it keeps running: it only creates a new one the next time it starts.
- The clock of the client computer, or of the server computer, has the wrong date or time.

## Possible solution
- Restart the server from the same folder. If the certificate expired, it shows `replaced TLS certificate: every client needs the new certificate`. Copy the new `server.crt` to every client.
- If the server started with `--cert` and `--key`, create a new certificate. See [Security](../app/security/README.md).
- Check that the date and time are correct on both computers.

_Documented on: 2026-12-01 (updated 2026-12-08)_
