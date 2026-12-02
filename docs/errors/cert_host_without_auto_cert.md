# Certificate address without automatic certificate
**Message:** `--cert-host requires --auto-cert`

## Description
The server did not start because `--cert-host` was given without `--auto-cert`.

## Cause
`--cert-host` only sets the address written in the certificate that `--auto-cert` creates. It does nothing with `--cert` and `--key`.

## Possible solution
- Add `--auto-cert`, for example `lightrdp server --bind 0.0.0.0 --auto-cert --cert-host 192.168.0.10`.
- Or remove `--cert-host` if you use your own files with `--cert` and `--key`.

_Documented on: 2026-12-01_
