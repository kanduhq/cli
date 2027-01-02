# Kandu CLI

`kandu` works with [Kandu](https://github.com/kanduhq/kandu) boards, cards and pages from the terminal. It is built for people and for coding agents: it prints tables in a terminal and JSON everywhere else.

```sh
kandu card list --assignee me
kandu card create --board Roadmap --title "Fix the sign-in redirect" --assignee me
kandu card move BREW-42 --column "In progress"
kandu card close BREW-42
```

## Install

```sh
brew install kanduhq/tap/kandu
```

Or on macOS and Linux with the install script, which checks the download against the release checksums, as the Windows one does:

```sh
curl -fsSL https://raw.githubusercontent.com/kanduhq/cli/0.x/scripts/install.sh | sh
```

On Windows, in PowerShell:

```powershell
irm https://raw.githubusercontent.com/kanduhq/cli/0.x/scripts/install.ps1 | iex
```

Both scripts read two environment variables. `KANDU_VERSION=v0.1.0` installs a given version, and `KANDU_INSTALL_DIR` picks where it goes. The default is `/usr/local/bin`, or `~/.local/bin` when that isn't writable; on Windows it is `%LOCALAPPDATA%\Programs\kandu`, which the script adds to your `PATH`.

Or download a binary from [Releases](https://github.com/kanduhq/cli/releases).

## Sign in

```sh
kandu auth login --url https://kandu.example.com
```

This opens Kandu in your browser. Choose a workspace and **Read only** or **Full access**, and you're signed in. What the CLI changes shows in Kandu under your name, marked "via Kandu CLI".

For scripts, CI and agents, skip signing in and set an access token from **Settings → Access tokens**:

```sh
export KANDU_URL=https://kandu.example.com
export KANDU_TOKEN=kandu_…
export KANDU_WORKSPACE=acme   # only when the token reaches more than one workspace
```

## Agents

```sh
kandu skill install     # teaches Amp, Claude Code, Codex and others to use kandu
kandu commands --json   # every command and flag, for discovery
```

Output is JSON whenever stdout is not a terminal; `--fields key,title` trims it. Errors go to stderr, and the exit code says what failed: `2` bad usage, `3` not found, `4` not signed in or not allowed, `5` rejected input. Commands never prompt outside a terminal; `delete` needs `--yes`.

## Develop

Needs Go 1.27.

```sh
git config core.hooksPath .githooks
go test ./...
go run ./cmd/kandu --help
KANDU_URL=http://localhost:8000 KANDU_TOKEN=kandu_… go run ./cmd/kandu card list
```

The first line turns on a check that stops a push containing a real key from your environment.

`go test ./...` also checks that every command calls only endpoints in Kandu's API spec, kept in `internal/cli/testdata/endpoints.json`. Refresh it after Kandu's API changes with `scripts/update-endpoints.sh ../kandu/docs/api/openapi.json`, or test against the latest spec without saving it: `KANDU_OPENAPI=https://kandu.example.com/docs/api/openapi.json go test ./...`.

Push a `v*` tag to release: the workflow builds every platform, publishes the release with `checksums.txt`, and updates the formula in `kanduhq/homebrew-tap` (it needs a `HOMEBREW_TAP_TOKEN` secret that can push there).

## License

Kandu CLI is open-source software licensed under the [MIT license](LICENSE).
