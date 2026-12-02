# Automatic certificate used with --cert or --key
**Message:** `--auto-cert cannot be used with --cert or --key`

## Description
The server did not start because two ways of giving a certificate were used at the same time.

## Cause
`--auto-cert` creates and uses `server.crt` and `server.key` in the current folder. `--cert` and `--key` give your own files. The server cannot use both.

## Possible solution
- To let the server create its certificate: `lightrdp server --bind <SERVER_IP> --auto-cert`.
- To use your own files: `lightrdp server --bind <SERVER_IP> --cert server.crt --key server.key`.

See [Security](../app/security/README.md).

_Documented on: 2026-12-01_
