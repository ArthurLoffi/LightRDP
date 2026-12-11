# Server certificate not trusted by the user
**Message:** `error: server certificate not trusted by the user`

## Description
The client asked whether to trust the server certificate (`Trust the new certificate? [y/N]` or `Trust it anyway? [y/N]`) and did not get `y`, so it did not connect. The certificate saved in `known_servers/servers` did not change.

## Cause
- The answer was not `y` or `Y` (for example `n`, `yes`, or just Enter).
- The input ended, or `Ctrl+C` was pressed while the question was shown.

## Possible solution
- Compare the fingerprint shown by the client with the `sha256=` the server shows when it starts. Run the client again and answer `y` only if they are the same.
- Anything typed before the question, or in the first second after it, is ignored and the question is shown again after `Answer ignored: too fast.`.
- Or copy the server's `server.crt` and pass it with `--ca server.crt`. See [Security](../app/security/README.md).

_Documented on: 2026-12-08_
