# Address for the automatic certificate missing
**Message:** `--auto-cert requires --cert-host when --bind is 0.0.0.0 or ::`

## Description
The server did not start because it does not know which address to write in the certificate.

## Cause
With `--bind 0.0.0.0` or `--bind ::` the server listens on every network connection of the computer, so the address the clients use in `--server` is unknown. The certificate is only valid for one address.

## Possible solution
- Add `--cert-host` with the IP address or name the clients use, for example `lightrdp server --bind 0.0.0.0 --auto-cert --cert-host 192.168.0.10`.
- Or use the computer's network IP in `--bind`: `lightrdp server --bind 192.168.0.10 --auto-cert`.

_Documented on: 2026-12-01_
