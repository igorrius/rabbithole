# Security policy

## Supported versions

rabbithole has no releases yet. Security fixes go to the `main` branch only.

## Reporting a vulnerability

Please do not open a public issue. Use GitHub's private form instead:
[Report a vulnerability](https://github.com/igorrius/rabbithole/security/advisories/new).

Include the commit you tested, your OS, the steps to reproduce, and the impact you expect.
The project has a single maintainer, so replies are best effort.

## What matters most

rabbithole runs locally and is often pointed at code you do not trust yet. Reports about these are especially welcome:

- reviewing a branch makes rabbithole execute code or configuration from that branch
- rabbithole changes the reviewed repository or its working tree
- the local server is reachable from another machine, or usable without its one-time token
- content of a reviewed change runs as script in the browser UI
- credentials or source code leak into logs, reports or the network
