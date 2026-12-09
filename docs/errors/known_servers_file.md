# Known servers file cannot be used
**Messages:**
- `error: known servers: read <FILE>: <CAUSE>`
- `error: known servers: write <FILE>: <CAUSE>`

## Description
The client could not read or save the certificates of known servers in `known_servers/servers`, in the folder where it runs, so it did not connect. Without `--ca`, the client uses this file on every `wss://` connection, also for servers with a certificate from a public certificate authority.

## Cause
The file or the `known_servers` folder cannot be read or written: wrong permissions, a read-only disk, or a folder with the same name as the file.

## Possible solution
- Check the permissions of the `known_servers` folder and of `known_servers/servers`. Only your user needs access to them.
- Run the client from another folder where you can write.
- Or copy the server's `server.crt` and pass it with `--ca server.crt`: the client then does not use the known servers file. See [Security](../app/security/README.md).

_Documented on: 2026-12-08_
