# Security policy

## Reporting a vulnerability

Please report security problems privately through GitHub: open the [Security tab](https://github.com/kanduhq/cli/security) and choose **Report a vulnerability**. Only the maintainers can see the report. If you can't use GitHub, email [security@kanduhq.com](mailto:security@kanduhq.com) instead.

Please don't open a public issue, pull request or discussion about it.

A useful report says what an attacker could do, which version you tested (`kandu version`), and the steps that show it. We'll acknowledge it within 3 working days and keep you posted until it's fixed. Once a fix ships, we'll publish an advisory and credit you, unless you'd rather we didn't.

## Supported versions

Fixes go into the latest `0.x` release. Please upgrade before reporting, in case the problem is already fixed.

## What's in scope

The `kandu` binary, the install script, the release archives and checksums, and the Homebrew formula. That includes how the CLI signs in, where it stores its token, and what it sends to a Kandu server.

Problems in the Kandu server itself belong in [kanduhq/kandu](https://github.com/kanduhq/kandu/security).

## Testing in good faith

Test against your own Kandu install and accounts. Never access, change or keep anyone else's data, and stop as soon as you've shown the problem. We won't take action against research that follows this policy.
