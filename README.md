# gh-relay

> Run it, and the failure evidence is already on screen.

Relay is a GitHub CLI extension (`gh relay`) that takes you from "my CI is red" to the lines that explain it, for the commit you are on. Humans get a terminal UI. Coding agents and scripts get a structured CLI. It is read-only: it never reruns, cancels or dispatches anything.

**Status:** early and actively developed (v0.2). The default branch may contain changes not yet in the latest release.

![Relay offline demo: a fictional failed CI run with where to look first and what to do next, its log, search, the key list and comparison context](assets/relay-demo.gif)

A silent recording of Relay's offline demo. All repository names, logs and history shown are synthetic. The failure-strength label describes the evidence, not the probability of a root cause.

Try it after installing v0.2.2 or later: `gh relay --demo`.

## Install

Requires [GitHub CLI](https://cli.github.com/) 2.x, logged in with an account that can read the repository you want to inspect.

```sh
gh auth status                          # must be logged in
gh extension install iamjaekim/gh-relay # downloads the binary for your OS/CPU
gh relay --version
```

Precompiled binaries ship for macOS (Apple Silicon `darwin-arm64`, Intel `darwin-amd64`) and Linux (`amd64`, `arm64`).

- Upgrade: `gh extension upgrade relay`
- Remove: `gh extension remove relay`
- Verify a download: compare with `checksums.txt` on the release.
- macOS: if the binary is ever blocked as "unidentified developer" (only happens when the file was downloaded through a browser), run `xattr -d com.apple.quarantine ~/.local/share/gh/extensions/gh-relay/gh-relay` or reinstall through `gh`.

## Use

```sh
cd path/to/your/repo
gh relay                 # TUI for the commit you are on
gh relay --brief         # short text, no TUI
gh relay --json          # versioned JSON for agents (see AGENTS.md)
gh relay --run <run-id> -R owner/repo   # a specific run (API run ID, not the #number)
gh relay explain <run-id> --json --max-lines 200
```

Arrows move, `enter` opens, `esc` or `←` goes back, and `?` lists every key on any screen.

| Key | Action |
| --- | --- |
| `↑` / `↓` (`j` / `k`) | move between jobs on the first screen; scroll in logs |
| `enter` | open the highlighted job's log |
| `←` / `→` (`[` / `]`) | switch between workflow runs on this commit |
| `l` | full failed-step logs, opened at the evidence line |
| `/` | search the fetched logs (case-insensitive); `↓`/`enter` next match, `↑` previous |
| `n`, `shift+enter` / `N` | next / previous match (`N` where the terminal cannot send `shift+enter`) |
| `tab` | next job log, for example matrix legs with the same failure |
| `e` | back to the evidence line |
| `c` | open the compared commit range, when available |
| `o` | open the run on GitHub |
| `pgup` / `pgdn` | scroll |
| `esc` / `←` | back |
| `?` | all keys |
| `q` | quit |

What to expect:

- **HEAD-exact.** Relay reports CI for the commit you have checked out, never "the latest run on the branch". An older run is shown only as labeled history.
- **Evidence and conservative attribution.** Evidence strength (`high`, `medium`, `low`, `unknown`) says how directly the log supports the line, not the probability of a cause. For failed jobs, `NEW`, `ALSO_ON_BASE`, `FLAKY`, or `UNKNOWN` compares observed job history; it does not prove what broke CI. An unverified relevant base stays `UNKNOWN`. The TUI loads attribution after the evidence and shows `c` when a comparison range is available.
- **Live.** The selected run loads first; other run details fill in afterward. Completed-attempt logs are reused in memory for the session. The TUI fetches up to 12 failure logs per run with four workers and marks omitted logs explicitly (open GitHub for the rest). `--json` and `--brief` keep their full collection semantics. The screen refreshes on its own with conditional API requests. Completed-step logs appear while the job is still running; a running step's log is labeled "not available yet". Right after a push Relay rechecks briefly before saying no run exists.
- **Honest gaps.** Missing logs, permission or SAML SSO problems, `[skip ci]` commits and unpushed commits are stated as such, never shown as success.
- Non-Actions checks on the commit are listed with their state; whether they are required is shown as unknown.

## Try it offline

With v0.2.2 or later, `gh relay --demo` lets you explore an authored, fictional CI
failure without a checkout, GitHub login or network requests. Install the
extension first using the instructions above, then run:

```sh
gh relay --demo
```

Press `enter` for the failing job's log, `/` to search (try `mongo`), `esc` to
go back, `↓` to move to the next job, `c` for comparison context, `?` for all
keys and `q` to quit. Every screen says **DEMO**. The failure,
repository, commits and history are synthetic, not observations about your code.
Browser links, rerun hints and auto-refresh are disabled in demo mode.

For noninteractive samples: `gh relay --demo --brief` or
`gh relay --demo --json` (which includes `"demo": true`). Demo mode cannot be
combined with `--repo`, `--branch`, `--run`, `--exit-status`, `logs` or `explain`.
Quit the demo and use `gh relay` in your own checkout to inspect real CI.
Installing Relay via `gh` still requires the normal installation prerequisites;
only running the bundled demo is offline.

## Coding agents

Use `gh relay --json` or `gh relay explain <run-id> --json`. See [AGENTS.md](AGENTS.md) and the [output contract 0.2](docs/json-contract.md) for attribution fields, budgets, missing data and opt-in CI exit codes (`--exit-status`). Schema `0.2` is the default and strict `0.1` parsers must migrate.

## Development

Requires Go 1.27+ and an authenticated `gh`. Relay reuses the `gh` login and never reads, prints or stores tokens.

```sh
make check          # gofmt, go vet, go test
make build          # ./gh-relay
make install-local  # gh extension install . (directory must be named gh-relay)
```

Releases are built locally, not on CI: check out the tag, then `make release-assets TAG=vX.Y.Z` writes the four binaries and `checksums.txt` to `dist/`, which are attached to a GitHub release.

Exit codes: `0` ok, `1` error, `2` usage, `4` authentication required; with `--exit-status`, `10` CI failed, `11` pending, `12` no run or unknown.

- Product requirements: [docs/PRD.md](docs/PRD.md)
- Evidence rules and fixtures: [docs/evidence-v0.md](docs/evidence-v0.md)
- JSON output contract: [docs/json-contract.md](docs/json-contract.md)

## License

[MIT](LICENSE)
