# Security
How LightRDP protects the connection between the two computers, and what you need to set up.

There are two protections, and both are needed:
- **Encrypted server connection (`wss://`)**: nobody on the network between a computer and the server can read or change what they send.
- **Safety code**: proves that the connection really ends at the other person's computer, even if the server itself was changed by an attacker.

## Encrypted server connection
When the server accepts connections from the network, it must use a certificate. The server refuses to start on a network address without one.

### 1. Create the certificate
The easiest way is to let the server create it. On the server computer, in the folder where you run LightRDP, replace `<SERVER_IP>` with its IP address on the network (for example `192.168.0.10`):
```bash
lightrdp server --bind <SERVER_IP> --auto-cert
```
The server creates two files in that folder, and reuses them every time it starts from the same folder:
- `server.crt`: the certificate. It is public. The clients can save it on their first connection (see step 3), or you can copy it to every computer that runs a client. The server shows its path, its SHA-256 fingerprint (of the certificate itself, not of the file) and its expiry date.
- `server.key`: the private key. Keep it only on the server computer and never share it. On Linux only your user can read it (permissions `0600`); on Windows only your user has access to it. The server never shows its content.

The certificate is valid for 90 days and only for the address in `--bind`, or in `--cert-host` (required with `--bind 0.0.0.0` or `::`). Use the same address in the clients' `--server`. The server does not replace the certificate while it is running. On the next start after the certificate expires, the address changes, or one of the files is missing or damaged, the server creates a new pair, keeps the old files as `server.crt.bak-<DATE>-<TIME>` and `server.key.bak-<DATE>-<TIME>` (it never overwrites a file), and shows `replaced TLS certificate: every client needs the new certificate`. Clients that saved the old certificate ask about the new one on their next connection (see step 3). Clients started with `--ca` need the new `server.crt`.

If you copy `server.crt`, use a channel you trust (for example a USB drive, or in person). Someone who swaps the file while it is copied can read and change the connection to the server.

#### Create it yourself with openssl
If you prefer, create the files with `openssl`:
```bash
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 365 \
  -keyout server.key -out server.crt -subj "/CN=LightRDP" \
  -addext "subjectAltName=IP:<SERVER_IP>"
```
This creates two files:
- `server.crt`: the certificate. It is public. Copy it to every computer that runs a client.
- `server.key`: the private key. Keep it only on the server computer and never share it.

The certificate is valid for 365 days and only for the IP address written in it. If the server IP changes, create the certificate again and copy the new `server.crt` to the clients.

To use a name instead of an IP, write `subjectAltName=DNS:<NAME>`, and use the same name in `--server`.

### 2. Start the server with the certificate
With the automatic certificate, step 1 already started the server. With your own files:
```bash
lightrdp server --bind <SERVER_IP> --cert server.crt --key server.key
```
The server shows `using TLS certificate` with the certificate path, its SHA-256 fingerprint and its expiry date, and the server line shows `tls=true`.

### 3. Start the clients
There are two ways for a client to trust the server certificate.

#### Save it on the first connection
Without `--ca`, the client saves the server certificate the first time it connects:
```bash
lightrdp host --id HOST --server wss://<SERVER_IP>:8080/ws
lightrdp join HOST --server wss://<SERVER_IP>:8080/ws
```
The first time, the client shows:
```
New server <SERVER_IP>:8080: saved its certificate in known_servers/servers
SHA-256: 3F:A1:...:9C
Check that the server shows the same sha256. If it does not, delete that line from known_servers/servers and do not use this network.
```
Compare this `SHA-256` with the `sha256=` the server shows when it starts, by phone, in person, or another way that does not go through LightRDP. If they are different, someone on the network may be pretending to be the server: press `Ctrl+C`, delete that line from `known_servers/servers`, and do not use that network.

The certificate is saved in the file `known_servers/servers`, in the folder where you run the client, with one line per server address (`<ADDRESS>:<PORT> sha256 <FINGERPRINT>`). On Linux only your user can read it (permissions `0600`); on Windows only your user has access to it. The same server reached by IP and by name has two lines.

When the server certificate is from a public certificate authority (it passes the normal check), the client connects as before and writes `<SERVER_ADDRESS>:<PORT> ca` in `known_servers/servers`, so it remembers that this server had a trusted certificate.

On the next connections the client checks that the server sends the same certificate (or, for a `ca` line, a certificate from a trusted authority), and shows nothing more. If it does not:
- The certificate changed, or a server recorded as `ca` sent a certificate this computer does not trust: the client shows the fingerprints and asks `Trust the new certificate? [y/N]`. Answer `y` only if the person who runs the server confirms the new `sha256=`. See [Server certificate changed](../../errors/server_certificate_changed.md).
- The saved certificate expired, or does not match the address in `--server`: the client asks `Trust it anyway? [y/N]`. See [Saved server certificate expired or for another address](../../errors/server_certificate_not_valid.md).

On the first connection, a certificate that does not match the address in `--server` is refused with the usual error, and nothing is saved. See [Certificate does not match the server address](../../errors/certificate_name_mismatch.md).

Like the other questions, anything typed before the question or in the first second after it is ignored, and only `y` or `Y` accepts. When the client runs from a script (not from a terminal), it does not ask and stops with an error instead.

#### Copy it and use --ca
On each client computer, with `server.crt` copied to the folder where you run LightRDP:
```bash
lightrdp host --id HOST --server wss://<SERVER_IP>:8080/ws --ca server.crt
lightrdp join HOST --server wss://<SERVER_IP>:8080/ws --ca server.crt
```
`--ca` tells the client to trust this certificate, and the client then does not use `known_servers/servers`. With `--ca`, a certificate that is not signed by it or by a public certificate authority is refused.

Either way, the client always checks the certificate: it is trusted only if a public certificate authority, the `--ca` file or the saved fingerprint vouches for it.

### Same computer only
If the server and the clients all run on the same computer, no certificate is needed: start the server without `--bind` (it listens on `127.0.0.1`) and leave out `--server` in the clients. `ws://` is only accepted for `localhost`, `127.0.0.1` and `::1`.

## Safety code
After the two computers connect, both show the same 6-digit code, for example:
```
Safety code: 482 913
```
The code is calculated from the encryption keys the two computers actually used to connect, and from a random value chosen by each computer. If someone is in the middle, the codes on the two screens are different.

### How the random values are exchanged
After the two computers connect, and before the code is shown, they exchange the random values over the encrypted connection, in this order:
1. The client sends a fingerprint (SHA-256) of its random value, without the value itself.
2. The host sends its random value.
3. The client reveals its random value. The host checks that it matches the fingerprint from step 1.

The client is bound to its value before it sees the host's value, and the host sends its value without knowing the client's value. This stops someone in the middle from trying many encryption keys until the two codes match: whatever they do, the codes match by chance only once in a million connection attempts, and every failed attempt is visible to both people. If the check in step 3 fails, the connection closes with [Safety code commitment mismatch](../../errors/safety_code_commitment_mismatch.md). If a message is missing, repeated or out of order, it closes with [Safety code exchange failed](../../errors/safety_code_handshake_failed.md).

Both computers must run a LightRDP version with this exchange. Older versions cannot connect to newer ones.

1. Compare the code with the other person by phone, in person, or another way that does not go through LightRDP.
2. On the host, answer `y` to `Accept "<ID>" and share your screen with this code? [y/N]` only if the code is the same, you know who is connecting, and you want them to see your screen.
3. On the client, answer `y` to `Same code on the host? [y/N]` only if the code is the same.

The chat and the screen sharing start only after both people answer `y`. Any other answer closes the connection on both computers.

If the codes are different, answer `n`, check the server address and certificate, and try again. If they are different again, do not use that network or that server.

## Things to know
- On the first connection to a server without `--ca`, the client trusts whatever certificate it receives for that address, even if the server has a certificate from a public authority. If someone on the network pretends to be the server at that moment, the client saves their certificate. After the first connection, any other certificate makes the client ask. Always compare the fingerprint with the server log after the first connection; the safety code still protects the connection between the two computers.
- The host is asked only after the two computers are connected. Anyone who knows the host ID can make the host connect and learn the host's IP addresses before the host answers. No chat message and no picture of the screen is exchanged before both people confirm.
- The server still sees the IP addresses of both computers.
- A new code is calculated for every connection, even between the same two computers.
