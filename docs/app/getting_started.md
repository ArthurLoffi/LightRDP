# Getting Started
How to connect two computers with LightRDP and start a session.

A session needs three parts:
- **Server**: helps the two computers find each other. It can run on either computer or on a third one.
- **Host**: the computer that will be accessed.
- **Client**: the computer that connects to the host.

## What you can do today
- Connect two computers on the same network.
- Send text messages between them. See [Chat](chat/README.md).
- See the host's screen on the client (Linux). See [Screen sharing](screen/README.md).

### Not available yet
- Controlling the other computer's mouse and keyboard.
- Sharing other resources as the host.
- Protecting the host with an access password. For now, the host confirms each connection by hand.
- Sharing copied text between the computers.
- Session history.

## Before you start
- Install LightRDP on each computer. See [Install](#install).
- All computers must be on the same network.
- Check the network rules in [Network](#network).

## Install
Download the files for your system from the [Releases page](https://github.com/ArthurLoffi/LightRDP/releases), together with `checksums.txt`. Replace `<VERSION>` below with the version you downloaded, for example `0.0.1`.

| System | File |
|---|---|
| Windows (64-bit) | `lightrdp_<VERSION>_windows_amd64.zip` |
| Linux (64-bit), any distribution | `lightrdp_<VERSION>_linux_amd64.tar.gz` |
| Debian, Ubuntu | `lightrdp_<VERSION>_linux_amd64.deb` |
| Fedora, RHEL, openSUSE | `lightrdp_<VERSION>_linux_amd64.rpm` |

On Linux, LightRDP needs the OpenH264 and PipeWire libraries for screen sharing. The `.deb` and `.rpm` packages install them; with the `.tar.gz`, install them as shown in [Screen sharing](screen/README.md#requirements).

### Check the download
In the folder with the downloaded files, check that they were not damaged:

Linux:
```
sha256sum -c checksums.txt --ignore-missing
```
Each file must show `OK`.

Windows (PowerShell):
```
$file = "lightrdp_<VERSION>_windows_amd64.zip"
$expected = (Select-String -Path checksums.txt -Pattern $file -SimpleMatch).Line.Split(" ")[0]
if ((Get-FileHash $file -Algorithm SHA256).Hash -ne $expected) { throw "checksum mismatch" } else { "OK" }
```
It must show `OK`.

If a file does not match, do not run it. Delete it and download it again.

### Linux
With the `.tar.gz`:
```
tar -xzf lightrdp_<VERSION>_linux_amd64.tar.gz
./lightrdp version
```
With the `.deb` or `.rpm` package, which installs `lightrdp` for every user:
```
sudo apt install ./lightrdp_<VERSION>_linux_amd64.deb
sudo dnf install ./lightrdp_<VERSION>_linux_amd64.rpm
```

### Windows
In PowerShell:
```
Expand-Archive lightrdp_<VERSION>_windows_amd64.zip
cd lightrdp_<VERSION>_windows_amd64
.\lightrdp.exe version
```
LightRDP is not signed yet, so Windows may show "Windows protected your PC" the first time. Click **More info** and then **Run anyway** only if the file passed the check above.

### Running the commands
The steps below use `lightrdp`. Run it from the folder where you extracted it: `./lightrdp` on Linux (just `lightrdp` if you installed the package), `.\lightrdp.exe` on Windows.

### From source
To run from the project code instead, install [Go](https://go.dev/dl/) 1.26.9 or newer, download the project, open a terminal in its folder, and replace `lightrdp` with `go run ./cmd/lightrdp` in every command.

## 1. Start the server
On the computer that will run the server, replace `<SERVER_IP>` with its IP address on the network (for example `192.168.0.10`).

Start the server with `--auto-cert`, so it creates the certificate that encrypts the connection:
```
lightrdp server --bind <SERVER_IP> --auto-cert
```
The first time, the server creates `server.crt` and `server.key` in the folder where you run it, and shows:
```
level=INFO msg="created TLS certificate" cert=<FOLDER>/server.crt sha256=3F:A1:...:9C expires=<DATE>
level=INFO msg="copy the certificate (not the key) to every client and pass it with --ca" cert=<FOLDER>/server.crt
level=INFO msg="signaling server listening" addr=<SERVER_IP>:8080 path=/ws tls=true
```
Write down the `sha256=` value: the host and the client show the same value on their first connection, so you can check that they reached this server. Never copy `server.key`: it stays on the server computer. Leave this terminal open.

Next time, start the server from the same folder: it shows `using TLS certificate` and keeps the same certificate, so the clients do not need a new copy. The certificate is valid for 90 days. The server does not replace it while it is running: restart it before the expiry date. On the next start after it expires, or after `--bind` changes, the server creates a new one, keeps the old files as `server.crt.bak-<DATE>-<TIME>` and `server.key.bak-<DATE>-<TIME>`, and shows `replaced TLS certificate: every client needs the new certificate`. The clients then ask whether to trust the new certificate on their next connection (clients started with `--ca` need the new `server.crt`).

To listen on every network connection of the computer, use `--bind 0.0.0.0` and give the address the clients use in `--cert-host`:
```
lightrdp server --bind 0.0.0.0 --auto-cert --cert-host <SERVER_IP>
```

You can also create the certificate yourself with `openssl` and use `--cert` and `--key`. The server then shows `using TLS certificate` with its `sha256=` and expiry date. See [Security](security/README.md).

| Option | What it does | Default |
|---|---|---|
| `--bind` | Network address the server listens on. `127.0.0.1` only accepts connections from the same computer. Use the computer's network IP to accept connections from the network, or `0.0.0.0` for every network connection of the computer. | `127.0.0.1` |
| `--port` | Port the server listens on. | `8080` |
| `--cert` | Certificate file. Encrypts connections (`wss://`). Required with `--key` when `--bind` is not `127.0.0.1`, `::1` or `localhost`. | none |
| `--key` | Private key file of the certificate. Required with `--cert`. | none |
| `--auto-cert` | Creates `server.crt` and `server.key` in the current folder if they are missing or no longer fit, and serves `wss://` with them. Cannot be used with `--cert` or `--key`. | `false` |
| `--cert-host` | IP address or name the clients use in `--server`, written in the `--auto-cert` certificate. Required with `--auto-cert` when `--bind` is `0.0.0.0` or `::`. | the `--bind` address |
| `--debug` | Shows more detailed messages. | `false` |

Example with another port:
```
lightrdp server --bind <SERVER_IP> --port 9000 --auto-cert
```

In the steps below, replace `<SERVER_IP>` with the same IP address.

## 2. Start the host
On the computer that will be accessed:
```
lightrdp host --id HOST --server wss://<SERVER_IP>:8080/ws
```
The first time, the host saves the server certificate in `known_servers/servers`, in the folder where you run it, and shows:
```
New server <SERVER_IP>:8080: saved its certificate in known_servers/servers
SHA-256: 3F:A1:...:9C
Check that the server shows the same sha256. If it does not, delete that line from known_servers/servers and do not use this network.
```
Check that `SHA-256` is the same as the `sha256=` shown by the server. If it is not, press `Ctrl+C`, delete that line and do not use this network. Next time, the host checks the certificate and does not show this again. If the server certificate changes, the host asks `Trust the new certificate? [y/N]`: see [Server certificate changed](../errors/server_certificate_changed.md). Instead of saving the certificate, you can copy the server's `server.crt` and add `--ca server.crt`. See [Security](security/README.md).

Then you will see:
```
Connected to server as "HOST"
Waiting for connections...
```
Tell the person who will connect the ID you chose (`HOST` in this example).

## 3. Connect to the host
On the other computer:
```
lightrdp join HOST --server wss://<SERVER_IP>:8080/ws
```
The first time, the client also saves the server certificate and shows its `SHA-256`: check it against the server, as on the host. Then you will see:
```
Connected to server as "<YOUR_ID>"
Request sent to "HOST"
Waiting for host confirmation...
```

## 4. Compare the safety code and accept
On the host, this appears:
```
Connection request from "<YOUR_ID>"
```
The two computers then connect, exchange random values for the code, and both show the same safety code:
```
Peer connection state changed: connected
Safety code: 482 913
```
The code is different on every connection. Both computers must run the same LightRDP version (`lightrdp version`): older versions cannot connect to newer ones.
The host is asked:
```
Accept "<YOUR_ID>" and share your screen with this code? [y/N]
```
On Windows, where screen sharing is not available, the host is asked `Accept "<YOUR_ID>" with this code? [y/N]`.
The client is asked:
```
Same code on the host? [y/N]
```
Compare the code by phone, in person, or another way that does not go through LightRDP. Each person types `y` and presses Enter only if the code is the same. On the host, also check the ID: only accept who you expect. Any other answer, or just Enter, closes the connection on both computers. If the codes are different, someone may be between the two computers: see [Safety code not confirmed](../errors/safety_code_not_confirmed.md).

Anything typed before the question appears, or in the first second after it, is ignored, and the question is shown again after `Answer ignored: too fast.`. Just answer again. This keeps a late answer meant for an earlier request from accepting someone else.

Both people must answer `y` within 60 seconds of the request. If the host answered `y` but the client has not confirmed in time, the host refuses the request: nothing is shared after a late confirmation. After a refusal, the host keeps waiting for new requests.

| What happens | Host shows | Client shows |
|---|---|---|
| Both answer `y` | The chat opens and the screen is shared | The chat opens and the host's screen is shown |
| Host answers anything else | `Request from "<YOUR_ID>" refused.` | `error: connection refused: refused by host` |
| Client answers anything else | `error: connection refused: safety code not confirmed` | `error: safety code not confirmed` |
| Both have not answered `y` within 60 seconds | `Request from "<YOUR_ID>" refused: timed out.` | `error: connection refused: timed out waiting for host` |

When both have answered `y`, both computers show:
```
 DataChannel 'chat' open! Type messages:
```
You can now use the [Chat](chat/README.md). Nothing typed before this line is sent. On Linux, the host then picks the screen to share and the client opens a window with it. See [Screen sharing](screen/README.md).

## Client commands and options
`lightrdp host` waits for someone to connect. `lightrdp join HOST_ID` connects to the host with that ID; the host ID is required.

| Option | What it does | Default |
|---|---|---|
| `--id` | Your ID on the server. If left empty, a random 6-character ID is created, for example `FO3TFX`. | random |
| `--server` | Address of the server. Use `wss://` for a server on another computer. `ws://` is only accepted for the same computer (`localhost`, `127.0.0.1`, `::1`). | `ws://localhost:8080/ws` |
| `--ca` | Certificate file to trust for `wss://`, for example the server's `server.crt`. Without it, a self-signed server certificate is saved in `known_servers/servers` on the first connection and checked on the next ones. With it, `known_servers/servers` is not used. | none |

If the server is on the same computer as the client and was started without `--bind`, you can leave out `--server`. If you changed the server port with `--port`, use the same port in `--server`.

Every command shows its options, defaults and examples with `--help`, for example `lightrdp join --help`. `lightrdp version` shows the version.

## Ending a session
Press `Ctrl+C` in the terminal of the host or the client, or close the screen window on the client.

The other computer ends the session right away and shows:
```
Session ended by the other computer.
```
If the other computer loses the network or LightRDP is killed, the other computer only notices after about 30 seconds. It then shows:
```
Peer connection state changed: disconnected
Peer connection state changed: failed
error: peer connection failed
```
This is expected. It may also show `server notice: target not found: <ID>` before that, which can be ignored.

After a session ends, the host stops. To accept a new connection, start the host again.

Press `Ctrl+C` in the server terminal to stop the server.

## Things to know
- **One session at a time.** While the host is in a session, or is connecting to or deciding on a request, other computers that try to connect get `error: connection refused: host busy`. See [Host busy](../errors/host_busy.md).
- **Only accept who you expect.** Anyone on your network who knows the host ID can send a request. Only answer `y` when you know who is connecting and the safety code is the same. Only run the host on networks you trust, and close it when you are done.
- **The host connects before it is asked.** Anyone who knows the host ID can make the host connect and learn its IP addresses before the host answers. No chat message and no picture of the screen is exchanged before both people confirm the code.
- **The server can go away.** Once the two computers are connected, the chat keeps working even if the server stops. The client shows `Signaling server disconnected; P2P chat continues.`.
- **Each ID can be used once.** Two computers cannot use the same ID at the same time. See [ID already registered](../errors/id_already_registered.md).

## Network
- The server computer must accept connections on the server port (`8080` by default, TCP).
- The host and the client must be able to send UDP traffic to each other.
- Firewalls such as `ufw` or `firewalld` may block this traffic. Only allow it from your local network, never from the internet.

## Something went wrong?
| What you see | Page |
|---|---|
| `Error: accepts 1 arg(s), received 0`, `Error: unknown command ...` or `Error: unknown flag: ...` | [Invalid arguments](../errors/invalid_arguments.md) |
| `error: transport: insecure server URL ws://<ADDRESS>/ws: use wss://` | [Insecure server address](../errors/insecure_server_url.md) |
| `WARNING: the certificate of the server <ADDRESS> changed.` or `error: server certificate for <ADDRESS> changed: ...` | [Server certificate changed](../errors/server_certificate_changed.md) |
| `WARNING: the certificate of the server <ADDRESS> expired or is not valid yet.`, `... is not valid for this address.`, or the same as `error: server certificate for <ADDRESS> ...` | [Saved server certificate expired or for another address](../errors/server_certificate_not_valid.md) |
| `error: server certificate not trusted by the user` | [Server certificate not trusted by the user](../errors/certificate_not_trusted_by_user.md) |
| `error: known servers: read ...` or `error: known servers: write ...` | [Known servers file cannot be used](../errors/known_servers_file.md) |
| `error: known servers: <FILE> line <N>: invalid entry` | [Invalid line in the known servers file](../errors/known_servers_invalid_entry.md) |
| `error: transport: dial wss://... x509: certificate signed by unknown authority` | [Server certificate not trusted](../errors/untrusted_certificate.md) |
| `error: transport: dial wss://... x509: certificate is valid for <NAME>, not <ADDRESS>` | [Certificate does not match the server address](../errors/certificate_name_mismatch.md) |
| `error: transport: dial wss://... x509: certificate has expired or is not yet valid` | [Server certificate expired or not yet valid](../errors/certificate_expired.md) |
| `error: --ca: ...` | [Invalid certificate file](../errors/invalid_ca_file.md) |
| `error: transport: dial ...` | [Cannot reach the signaling server](../errors/server_unreachable.md) |
| `error: server: id already registered` | [ID already registered](../errors/id_already_registered.md) |
| `error: server: target not found: <ID>` | [Host not found](../errors/peer_not_found.md) |
| `error: connection refused: host busy` | [Host busy](../errors/host_busy.md) |
| `error: connection refused: refused by host` | [Refused by the host](../errors/refused_by_host.md) |
| `error: connection refused: timed out waiting for host` | [Host did not answer in time](../errors/confirmation_timeout.md) |
| `error: safety code not confirmed` or `error: connection refused: safety code not confirmed` | [Safety code not confirmed](../errors/safety_code_not_confirmed.md) |
| `error: safety code commitment mismatch` or `Request from "<ID>" dropped: safety code commitment mismatch` | [Safety code commitment mismatch](../errors/safety_code_commitment_mismatch.md) |
| `error: safety code handshake failed: ...` or `Request from "<ID>" dropped: safety code handshake failed: ...` | [Safety code exchange failed](../errors/safety_code_handshake_failed.md) |
| `error: signaling server disconnected: ...` | [Signaling server disconnected](../errors/server_disconnected.md) |
| `error: peer connection failed` | [Peer connection failed](../errors/peer_connection_failed.md) |
| Server: `--cert and --key must be used together` | [Certificate or key missing](../errors/tls_flags_incomplete.md) |
| Server: `--cert and --key are required when --bind is not a loopback address` | [Encryption required on the network](../errors/tls_required.md) |
| Server: `server stopped err=... tls: ...` | [Server cannot load the certificate](../errors/server_tls_files.md) |
| Server: `--auto-cert cannot be used with --cert or --key` | [Automatic certificate used with --cert or --key](../errors/auto_cert_with_cert_flags.md) |
| Server: `--auto-cert requires --cert-host when --bind is :: or 0.0.0.0` | [Address for the automatic certificate missing](../errors/cert_host_required.md) |
| Server: `--cert-host must be an IP address or a host name` | [Invalid certificate address](../errors/invalid_cert_host.md) |
| Server: `--cert-host requires --auto-cert` | [Certificate address without automatic certificate](../errors/cert_host_without_auto_cert.md) |
| Server: `error: auto certificate: ...` | [Automatic certificate files cannot be used](../errors/auto_certificate_files.md) |

All known errors are listed in [Known errors](../errors/README.md).
