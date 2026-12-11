# Saved server certificate expired or for another address
**Messages:**
- `WARNING: the certificate of the server <ADDRESS> expired or is not valid yet.` followed by `Trust it anyway? [y/N]`
- `WARNING: the certificate of the server <ADDRESS> is not valid for this address.` followed by `Trust it anyway? [y/N]`
- `error: server certificate for <ADDRESS> expired or is not valid yet` / `error: server certificate for <ADDRESS> is not valid for this address` (the client runs from a script, so it cannot ask)

## Description
The server sent the same certificate this computer saved in `known_servers/servers`, but the certificate is outside its validity period, or it was made for another address than the one in `--server`.

## Cause
- The certificate expired. A certificate created with `--auto-cert` is valid for 90 days, and the server only replaces it when it starts again.
- The clock of the client computer, or of the server computer, has the wrong date or time.
- `--server` uses another IP or name than the one written in the certificate (for example the server was started with `--cert-host <NAME>` and the client uses the IP).

## Possible solution
- Restart the server so it creates a new certificate. The client then shows [Server certificate changed](server_certificate_changed.md): compare the new sha256 with the server log before you answer `y`.
- Use in `--server` the IP or name written in the certificate.
- Check that the date and time are correct on both computers.
- If you know why the certificate is in this state and trust the server, answer `y` to connect this time.

_Documented on: 2026-12-08_
