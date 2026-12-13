# Host did not answer in time
**Message:** `error: connection refused: timed out waiting for host`

## Description
Your connection request was not accepted by both people within 60 seconds.

## Cause
The 60 seconds start when the request arrives at the host. They cover connecting the two computers, the host's answer to `Accept "<YOUR_ID>" and share your screen with this code? [y/N]` and your answer to `Same code on the host? [y/N]`. If the host or you do not answer in time, or the computers take too long to connect, the request is refused. The host refuses even after answering `y` when your answer did not arrive in time, so a late confirmation never starts screen sharing.

## Possible solution
- Ask the person at the host to watch the host terminal, and answer the question on your side quickly.
- Try again.

_Documented on: 2026-11-16 (updated 2026-12-12)_
