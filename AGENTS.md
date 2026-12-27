# Kandu CLI

Go, standard library only. Adding a module needs Chris's approval.

- `internal/api` is the JSON:API client; `internal/auth` the browser sign-in (OAuth with PKCE, loopback redirect, dynamic client registration); `internal/cli` the commands; `skills/kandu/SKILL.md` the agent skill embedded in the binary.
- Every command must work for an agent: JSON when stdout is not a terminal, errors on stderr with the exit codes in `internal/cli/ctx.go`, no prompt outside a terminal, and examples in its help.
- Name commands and flags after Kandu's own words (promote, postpone, triage), not Fizzy's.
- `internal/cli/endpoints_test.go` runs every command against a fake Kandu and fails on any request to an endpoint missing from `internal/cli/testdata/endpoints.json`, or on a command it doesn't run. Add each new command to `everyCommand`. Refresh the endpoints with `scripts/update-endpoints.sh <path or URL of Kandu's openapi.json>` whenever Kandu's API changes, and commit the diff.
- The fake server proves the CLI calls documented endpoints, not that it reads their responses right: try a new command against a running Kandu before it ships.
- Branches work like Laravel's: `main` is where work lands and never ships; `0.x` is the release branch and the default. A release is a `v0.y.z` tag on `0.x`, and the Release workflow refuses a tag that isn't on its `N.x` branch. The install scripts are served from `0.x`, so a change to `scripts/install.sh` or `scripts/install.ps1` reaches users only once it is on `0.x`.
- Run `gofmt -l .`, `go vet ./...` and `go test ./...` before committing.
- When a command or flag changes, update the CLI guide in the Kandu repo (`app/Support/ApiGuides.php`, the `cli` guide) to match.
