# Security policy

## Reporting a vulnerability

Please don't open a public issue for security problems. Report them privately through [GitHub's advisory form](https://github.com/imcollapse/Refrain/security/advisories/new) instead.

Include what you found, how to reproduce it, and what an attacker could do with it.

## Supported versions

Only the latest commit on `main` receives security fixes.

## Keeping your node safe

- Set a long, random `REFRAIN_PASSWORD`. Every request is authorised with it.
- Don't expose Refrain directly to the internet unless you have to. Put it on a private network with your bot, or behind a firewall that only allows your bot's address.
- Never commit your `.env`. It holds your Deezer session and API credentials.
