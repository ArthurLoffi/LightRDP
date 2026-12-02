# Invalid certificate address
**Message:** `--cert-host must be an IP address or a host name`

## Description
The server did not start because the address for the automatic certificate is not valid.

## Cause
The value of `--cert-host` (or of `--bind` when `--cert-host` is not given) is not an IP address or a host name, or it is `0.0.0.0` or `::`, which clients cannot connect to. Host names may only use letters, digits, `-` and `.`.

## Possible solution
- Use the same IP address or name the clients put in `--server`, for example `--cert-host 192.168.0.10` or `--cert-host server.lan`.
- Write an IPv6 address without brackets, for example `--cert-host fd00::10`.

_Documented on: 2026-12-01_
