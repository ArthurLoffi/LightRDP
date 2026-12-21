# Application Docs
How to use the application and the features it offers.

## Pages
- [Getting Started](getting_started.md): how to install LightRDP, run the server, start a host, connect to it, compare the safety code, accept a connection and end a session.
- [Chat](chat/README.md): sending text messages during a session.
- [Screen sharing](screen/README.md): seeing the host's screen on the client during a session (Linux and Windows).
- [Security](security/README.md): creating the server certificate (automatically with `--auto-cert` or with `openssl`), connecting with `wss://`, and comparing the safety code.

## How to document
This folder holds one file covering the basic usage of the project ([Getting Started](getting_started.md)):
- How to open a connection
- How to accept a connection
- How to share resources as the host (see [Screen sharing](screen/README.md))

Other features must be documented in their own folders, for example:
- `chat/`
- `history/`

## For agents
Document every change to the code here. This is user-facing documentation: avoid technical jargon and repetitive text.
