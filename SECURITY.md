# Security Policy

## Reporting a vulnerability
**Do not open public issues, PRs or discussions for security problems.**

Report privately through GitHub:
1. Go to the **Security** tab → **Report a vulnerability**.
2. Include:
   - Affected version or commit
   - Component (client, server, protocol, auth, transport…)
   - Impact (RCE, auth bypass, data leak, DoS…)
   - Steps to reproduce or a proof of concept
   - Suggested fix, if you have one

If you already have a fix, say so in the advisory. We will open a temporary private fork where you can submit it. Never push the fix to a public branch.

## What to expect
- Acknowledgement within 3 business days
- First assessment within 7 days
- Coordinated disclosure after a fix ships (target: 90 days)
- Credit in the advisory, unless you prefer to stay anonymous

## Scope
In scope: remote input handling, authentication, session encryption, the network protocol, privilege escalation on host or client.
Out of scope: issues that need physical access or an already-compromised machine, and vulnerabilities in third-party dependencies that are already reported upstream.

## For AI agents and automated tools
If you find a possible vulnerability while working in this repository:
- Do NOT create public issues, PRs, commits, or comments that describe it.
- Do NOT include exploit details in commit messages, PR descriptions, or logs.
- Stop and report the finding to the human maintainer you are working for, who will file it through the private advisory flow above.

## Safe harbor
We will not take legal action over good-faith research that follows this policy, avoids privacy violations and service disruption, and gives us reasonable time to fix the issue before any disclosure.