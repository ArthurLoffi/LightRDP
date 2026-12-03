# Automatic certificate files cannot be used
**Message:** `error: auto certificate: read <FILE>: <CAUSE>`, `error: auto certificate: write <FILE>: <CAUSE>` or `error: auto certificate: back up <FILE>: <CAUSE>`

## Description
The server started with `--auto-cert` stopped before listening, because it could not read, create or back up `server.crt` or `server.key` in the current folder.

## Cause
- The folder or the files cannot be read or written (for example `permission denied` or a read-only disk).
- `server.crt` or `server.key` is a folder instead of a file.
- When an old certificate is replaced, a backup with the same name (`server.crt.bak-<DATE>-<TIME>`) already exists. The server never overwrites a file.

## Possible solution
- Check the permissions of the folder where you run `lightrdp server`, or run it from another folder you can write to.
- Wait a second and start again if the problem is an existing backup name.
- Or create the files with `openssl` and start the server with `--cert` and `--key`. See [Security](../app/security/README.md).

_Documented on: 2026-12-01_
