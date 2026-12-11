# Invalid line in the known servers file
**Message:** `error: known servers: <FILE> line <N>: invalid entry`

## Description
A line of `known_servers/servers` is not in the expected format, so the client stopped without changing the file.

## Cause
The file was edited by hand or damaged, or it has two lines for the same server address. Each line must be:
```
<ADDRESS>:<PORT> sha256 <FINGERPRINT>
```
for example `192.168.0.10:8080 sha256 3F:A1:...:9C`, or `<ADDRESS>:<PORT> ca` for a server with a certificate from a public certificate authority, with the address in lowercase, IPv6 addresses in brackets (`[::1]:8080`), and the fingerprint as 32 uppercase pairs separated by `:`.

## Possible solution
- Fix or delete the line given in the message. If you delete it, the next connection to that server saves its certificate again: compare the fingerprint the client shows with the server log.
- Keep only one line per server address.

_Documented on: 2026-12-08_
