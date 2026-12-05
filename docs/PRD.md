# Relay PRD

> Run it, and the failure evidence is already on screen.

Last updated: 2026-12-03 · Author: Jae Wook Kim (@iamjaekim) · Status: living design document; v0.1 and v0.2 have shipped. Sections keep the original design reasoning; shipped behavior is described in the README and the [JSON contract](json-contract.md).

## 1. Product definition and current state

Relay is a GitHub CLI extension that removes the hunt for *why* a GitHub Actions run failed. Humans get a TUI; coding agents and scripts get a structured CLI. It is not a nicer run list. It is the fastest path from "my CI is red" to the evidence that explains it, for the commit you are working on.

- **Direction:** `gh relay`, a Go CLI + TUI distributed as an official `gh` extension.
- **What exists today:** an interactive TUI mockup with sample data (internal), a read-only API exploration against real repositories (Section 9), and a hands-on benchmark of the closest tools (Section 4). There was no Relay code yet when this section was written.
- **Repository:** this repo. All changes land through PRs for change tracking.
- **Language:** English. The audience is global.
- Command names, keys, schemas and tech choices below are proposals to validate during implementation, not shipped behavior.

## 2. Goals, audience and decisions

### Goals

- **Primary:** a toy project that is genuinely useful, plus reputation. No revenue goal, no paid tier, no telemetry.
- **Holiday goal (by Sun 2026-11-29):** a working TUI that is good enough to use daily on real repositories, plus the JSON surface for agents. A public release is not required for this milestone.

### Audience

- Engineers working on personal projects, and engineers at companies, who use GitHub Actions on github.com.
- Coding agents (Claude Code, Codex, Cursor and similar) that need CI state and failure evidence in a parseable form.

### Jobs to be done

- **Developer:** "Tell me which check failed on the code I just pushed, and show me the lines that explain it."
- **Agent:** "Give me the CI state and failure evidence for the current commit, in a stable format, within an output budget."

### PM decisions (2026-11-26)

| Topic | Decision |
|---|---|
| Authentication | Reuse the existing `gh` login. Relay never asks for, stores or prints a token. No OAuth app, no SSO implementation. |
| Write actions | v0.1 is read-only. Rerun and cancel are out of scope (see 8.3). |
| Scope | GitHub Actions first. Non-Actions checks on the same commit are summarized, not diagnosed (see 7.5). |
| Audience | Personal and company engineers. Company use works through the user's own `gh` credentials. |
| Docs | English, in this repository (`docs/`). |
| Visibility | Repository stays private until there is something worth showing. (It went public with v0.2.1 under the MIT license, on a fresh history.) |

## 3. Problem

Today's path to a failure is Actions → run → job → expand step → scroll → find the error. Matrix jobs repeat the same failure several times, and it is easy to open an old failure that has nothing to do with the current branch. Replacing clicks with keystrokes does not fix this: the cost is the navigation itself, not the input device.

## 4. Competitive landscape

GitHub Actions TUIs already exist. Relay should not rebuild them. The table is based on public READMEs (2026-11-26); gh-hound and gh-enhance were also tested hands-on against real failures the same day.

| Tool | What it does well | What it opens on |
|---|---|---|
| [gh-hound](https://github.com/indrasvat/gh-hound) | Closest overlap. Branch-scoped runs, failing step, de-noised excerpts, folding of repeated log lines, agent JSON with exit codes, flake and regression ("diff") verdicts, pace estimates, rerun/cancel/dispatch, artifacts, caches. Very broad and actively developed (v0.11.0, 2026-11-22). | Tested: a welcome splash, then a branch-scoped run list. `Enter` opens the run with the failed job and step focused; the log takes further keys and opens at line 1. |
| [gh-enhance](https://github.com/dlvhdr/gh-enhance) | Polished, fast, from the gh-dash author (256 stars). Runs, jobs, steps and logs in columns; integrates with gh-dash per PR. | Tested: a runs/jobs/steps/log layout with the run selected and an empty log pane; the step list starts at step 1, not the failing step. |
| [gha-tui](https://github.com/altinukshini/gha-tui) | Operations console: runs, workflows, metrics, cache, runners; matrix-aware job grouping; failed-step jump; regex log search; run management. | A five-tab dashboard (README). |
| [lazyactions](https://github.com/nnnkkk7/lazyactions) | lazygit-style panes, log streaming, dispatch, cancel/rerun, fuzzy filter. | A pane layout of workflows and runs (README). |
| [gama](https://github.com/termkit/gama) | Workflow dispatch with inputs, history, live refresh (483 stars). | A workflow manager (README). |
| Others: [gh-actions-dash](https://github.com/ryo246912/gh-actions-dash), [github-actions-tui](https://github.com/swibrow/github-actions-tui), [gha](https://github.com/LockeAG/gha), [gh-watch-runs](https://github.com/Theacebutler/gh-watch-runs), [`gh run`](https://cli.github.com/manual/gh_run) | Dashboards, log viewers, watch, rerun. | Run lists (README). |

### Hands-on findings (2026-11-26)

- **No evidence at zero input.** Neither gh-hound nor gh-enhance showed failure evidence without input. gh-hound needed at least two keys to reach the failing step; gh-enhance needed more and its log pane was still empty in our capture.
- **Excerpts missed the explaining line.** On 3 of 3 sampled CI failures, gh-hound's agent JSON excerpt did not contain the line that explains the failure: it surfaced lint errors from an earlier non-failed step (CI #30), a generic "Failed to update packages" instead of the lockfile message (CI #9), and an info line instead of the single analyzer error (CI #6). Its Dependabot excerpt was reasonable.
- **Aggregator jobs count as failures.** Both tools present a `CI result` gate job as a failure on equal footing with the real one.
- **Table stakes, not differentiators:** gh-hound's auto-focus of the failed job and step, and its log folding, both work well. Relay must match them.

Small sample, one version per tool, agent surface only for the excerpt comparison. The failures came from a private app repository, so the raw benchmark notes are not published.

### Where Relay is different

Parity features (log search, folding repeated lines, failed-step focus, JSON output, exit codes) are table stakes, not reasons to exist. Relay differentiates only where the others are silent or measurably weak:

1. **It opens on the answer, not a list.** `gh relay` lands directly on the failure brief for the current commit: verdict, failing check, evidence. Confirmed hands-on: the closest tools land on a splash, list or empty log pane.
2. **HEAD-exact targeting.** It reports CI for the commit you are on, not "the latest run on the branch", and is explicit about uncommitted or unpushed local changes.
3. **Ranked evidence with a reason and an evidence strength.** Candidates are ranked (failed step before other steps, cause before cascade, specific before generic, real job before aggregator), each with "why this line" and a strength label. The benchmark showed this is where existing excerpts fail.
4. **Failure signatures grouped across jobs.** Identical failures across matrix legs and attempts collapse into one group with the affected jobs listed. Other tools group jobs, not failures.
5. **Evidence while the job is still running.** Logs of completed steps were retrievable before the job finished (Section 9). Relay shows them as soon as they exist instead of waiting for the job.
6. **A budgeted brief for agents.** `gh relay explain --json` returns the same ranked evidence the TUI shows, sized to an explicit line/byte budget.

Out of scope on purpose, because others already do it well: dispatch forms, cache management, runner monitoring, artifacts, deployment approvals, metrics dashboards. Flake and regression verdicts are a v0.2+ question, and gh-hound already has them.

**Risk:** gh-hound covers much of the same agent surface and ships fast. Relay's bet is the zero-input first screen plus evidence quality. If either stops being true, narrow scope further rather than add breadth.

## 5. UX principles

### P1. Zero extra input on the default path

In an authenticated repository, `gh relay` shows the target run's state and the available failure evidence without selecting a run, a job or a step. Zero clicks and zero extra keystrokes. Adding shortcuts does not count as solving this.

Applies when the repository and target can be determined, read access exists and logs are available. Missing auth, an ambiguous repository or missing logs are shown with the reason and a next step, and are not counted as zero-input successes.

### P2. Find context automatically, never hide a guess

Show the repository, branch, HEAD SHA, and the run's commit and time. Never present an old failure that was followed by a success as the current failure. "No run for the current commit" is better than an auto-selected wrong target.

### P3. Summary and evidence on the same screen

Verdict, failing check, file and line (when known) and the actual error excerpt appear together. No overview/log tab switching to understand what happened. Successful jobs take little space so failures get the room.

### P4. Group duplicate failures, keep the raw text

Group matching failures across matrix jobs and retries by a normalized signature, and show how many jobs are affected and which. A matching signature is not proof of the same root cause. The individual job and the original log stay one step away.

### P5. Only "more" is optional

Switching runs, opening the full log, searching and opening GitHub are optional. Understanding the default screen must never require help, a command palette or a JSON view. Every core action works from the keyboard; the mouse is never required. No splash screens.

### P6. Separate facts, guesses and missing data

"Test failed", "2 jobs share this signature" and "log not available yet" are observations. Unverified causes and repro commands are never printed as facts. Without history, flakiness is "not enough history", not a verdict.

### P7. Humans and agents see the same evidence

The TUI and JSON output share one fetch-and-normalize engine. Agents never need to scrape the screen or strip ANSI codes. Relay does not send logs to any external model.

## 6. Target selection rules

This priority order is a product contract to implement and test.

1. An explicit repository or run ID wins.
2. With no arguments, use the current Git repository and the HEAD SHA.
3. If HEAD has several workflow runs, summarize them together at the commit level: failed, running and passed are separated, and available failure evidence comes first. Never silently pick one workflow and hide the rest.
4. Retries default to the latest attempt. Earlier attempts are shown as history.
5. If HEAD has no run, show "No run for the current commit". Earlier runs on the branch appear only as secondary history, labeled with their SHA.
6. If the working tree has uncommitted changes or HEAD is not pushed, say so: CI results describe the pushed commit, not local changes.
7. Detached HEAD queries by SHA. Outside a repository, or with several remotes where the target is ambiguous, print the fix (for example `--repo owner/name`). Non-interactive mode never stops to ask a question.
8. Right after a push the run may not be visible yet. Re-check for a short grace period before reporting that no run exists.
9. Only commit-triggered runs count toward the verdict (`push`, `pull_request`, `pull_request_target`, `merge_group`, `workflow_dispatch`, `workflow_run`). Scheduled jobs, comment and issue bots, and Dependabot dependency-graph runs also report the default branch SHA but say nothing about the change; they are listed separately and never decide the verdict. Found while dogfooding on `cli/cli`, where a failed scheduled triage job made a green commit look red.
10. If the HEAD commit message contains a skip marker such as `[skip ci]`, say that no run is expected instead of "no run yet". Found while dogfooding on a private app repository whose `main` HEAD was a `[skip ci]` commit.

## 7. First screen and behavior by state

### 7.1 Failure

Must show:

- Repository, branch, SHA, run time, run and attempt identifiers.
- Overall state (failed, running, passed) across the commit's workflows.
- Failing job and step, the ranked evidence excerpt, file and line when available.
- Failure signature groups and the jobs in each.
- Log coverage: full, excerpt, or partial.

On large terminals, recent runs can sit in a secondary panel. On small terminals (down to 80×24), recent runs and successful jobs give way to the current failure evidence. Never push the key error off screen to fit every panel.

### 7.2 In progress

Show live state and completed checks, refreshing automatically. When a completed step's log is available, show it before the job finishes. A running step without a log is labeled "not available yet". When the run completes, the same screen updates in place. Quitting is always immediate. Line-by-line live streaming has not been verified and is not promised; API behavior may vary by GitHub environment.

### 7.3 Success

State clearly that the current commit passed. Never open an older failure instead.

### 7.4 Missing logs and permission errors

A run can be known to have failed while its logs are not yet available, expired or deleted. That is never "no errors" or "success". Distinguish, where possible: not authenticated, no repository access, SAML SSO authorization required for the organization, log not available, network or rate limit. Each comes with the next step (for example re-authorizing the `gh` token for the organization).

### 7.5 Other checks on the same commit

Users usually want to know why their PR is blocked, and that is not always an Actions run. Relay lists non-Actions checks and commit statuses on the same commit with name, state and link, so a red external check is never hidden behind a green Actions summary. Relay does not fetch or parse their logs. Whether a check is required is shown only when GitHub exposes it to the user; otherwise it is "unknown".

## 8. CLI contract, auth and safety

### 8.1 Commands (proposal)

```bash
gh relay                 # TUI in a terminal: the current commit's failure brief
gh relay --brief         # non-interactive text: state, top evidence, data limits
gh relay explain <run-id> --json --max-lines 200
gh relay runs --branch <branch> --json
gh relay logs <run-id> --failed --max-lines 200
gh relay watch <run-id> --format ndjson
```

- `←/→`: move between runs; evidence updates with the selection. (Shipped later: `↑/↓` moves job focus and `enter` opens its log.)
- Shipped job-list DX: show failed jobs by default when failures exist (including failed steps of running jobs), otherwise all jobs. `f` toggles Failed/All; `s` searches job names case-insensitively. Matching/total counts and the active mode are visible. `Enter` applies the query, then `Enter` opens the focused job; `Esc` cancels editing or clears an applied query. `Ctrl+U` clears the draft. Mode/query/focus stay with each run attempt; filtering never changes evidence or JSON/brief output. `/` remains log-content search.
- `/`: search the logs fetched so far; partial logs state the searched range. `Enter` / `Shift+Enter` move between matches. "No matches" is distinct from "nothing to search".
- `o`: open the selection on GitHub. `q`: quit.
- When stdout is not a terminal, never start the TUI. Default to concise plain text; structured output requires `--json`.
- In JSON/NDJSON modes, stdout carries only that format. Progress and diagnostics go to stderr.
- A successful lookup is not a CI pass. The default exit code reports whether Relay worked; reflecting the CI result in the exit code is an explicit mode (for example `--exit-status`). The exact mapping is fixed and documented before v0.1.

### 8.2 Authentication

- Reuse the user's `gh` credentials through the official library (`go-gh`), which honors `gh auth login`, `GH_TOKEN` and `GH_HOST`. Relay does not read credential files directly and never prints, logs or caches tokens.
- No OAuth app, device flow or SSO implementation. SAML SSO organizations work when the user's `gh` token is authorized for them; when it is not, Relay explains how to fix it.
- GitHub Enterprise Server should work through `gh`'s host configuration, but it is untested and not a v0.1 gate.
- Relay requests only read endpoints in v0.1, even though the reused token usually carries broader scopes (`repo`, `workflow`). The broader scopes are a reason to keep v0.1 read-only, not a license to write.

### 8.3 Read-only v0.1

- No rerun, cancel, dispatch, code edits or pushes.
- For a rerun, Relay can show the equivalent official command (for example `gh run rerun <id> --failed`) as copyable text, or open GitHub with `o`. It never runs it.
- Rerun from the TUI is a v0.2 candidate, only behind explicit confirmation, and only after evidence quality is proven.

### 8.4 Agent data and safety

- A versioned JSON schema with stable field types. A short agent usage guide ships in the repository alongside it (for example in `AGENTS.md`).
- Distinguish the API run ID from the display run number and the attempt.
- Include repository, SHA, run/job/step identity, observed state, evidence text and location, failure groups, evidence strength, selection reason, log coverage and limits.
- Never collapse unknown, partial or unavailable data into empty arrays or success.
- Provide output budgets (`--max-lines`, `--max-bytes`) and say when output was truncated.
- Log content is untrusted. Relay never executes instructions or shell commands found in logs, sanitizes terminal control sequences, and never turns links or paths into actions without validation.
- No repro command unless a verified one exists.
- No analytics, no AI calls, no usage collection. Any local cache is treated as sensitive, with its scope, retention and deletion documented.

## 9. Log access and evidence selection

### 9.1 Real data access findings (2026-11-26)

Read-only calls only. Private repositories were accessed with the author's existing `gh` login. This validated API behavior, not a Relay implementation.

- A private app repository, failed CI #30: downloaded the run ZIP, the API job log (1,652 lines) and the failed `Test` step log (1,340 lines). An earlier step in the same job also contained a lint `##[error]` but was not the step the API marked as failed. Picking the first error marker would have picked the wrong evidence.
- The same repository, passed CI #31: run ZIP and job logs downloaded.
- [Public cli/cli completed run](https://github.com/cli/cli/actions/runs/45813022435): completed job log downloaded.
- [VS Code in-progress job](https://github.com/microsoft/vscode/actions/runs/45812884266/job/139885004176): a completed step's log downloaded; the running step returned 404; the full job log returned a download link whose file was 404. One public job only; do not generalize to all runners.
- A second private repository, a run awaiting approval: run visible, no jobs, log 404. An older failed run also returned 404; the cause (retention, deletion, permissions) cannot be determined from the response.
- `gh` 2.45.0 `run view --log-failed` exited successfully with empty output on run #30, while the REST step log was available. The cause and other CLI versions are unverified.

Still to verify: least-privilege tokens, SAML SSO organizations, GitHub Enterprise Server, retried attempts, large matrices, in-progress log availability across runners, and live streaming.

### 9.2 Fetch strategy

1. Fetch run, attempt, job and step state through the REST API, then request the failed step's log first.
2. If the step log is unavailable, try the job log, then the run ZIP. Record the source, range, mapping uncertainty and gaps. Never assume every fallback works in every state.
3. Handle GitHub's short-lived redirect download links immediately. Never forward GitHub auth headers to the redirect host; never log or print links or tokens.
4. Reuse `gh` authentication, but never treat `gh run view` text output as a data contract.

### 9.3 Evidence selection rules v0 (design, not yet validated)

Goal: show the raw lines that help the user decide what to do next, with zero extra input, instead of an aggregate "something failed" message. These heuristics are unvalidated. Facts, guesses and missing data stay separate; TUI and JSON use the same evidence.

**Scope**

- Start with failed jobs and failed steps in the latest attempt. Other attempts are history.
- Without a failed step log, fall back to the job log, then the run ZIP, and flag uncertain step mapping or partial logs. Cancelled, timed-out or approval-blocked runs show their real state and available information even with no failed step.
- Demote an aggregator job (for example a final "CI result" gate) only on strong evidence: other jobs failed, and its output is just a report of their failure plus an exit code. Never decide by job name alone; use workflow `needs` data as supporting evidence when available. If the aggregator is the only failure, or the call is uncertain, keep it visible. Its state and raw log are always reachable.
- Errors in steps that did not fail are secondary signals. If state and log disagree, do not silently override the state.

**Candidate extraction**

- Sanitize ANSI and control characters and parse timestamps while keeping the raw text and source. Each candidate records run, attempt, job, step, 1-based line range in the original log, link and full/partial coverage. Unknown mapping means unknown location.
- `Process completed with exit code N` supports the fact of failure but ranks below specific causes. Inspect bounded context around it so keyword-free diagnostics are not missed. With no other evidence, show the exit code itself.
- Recognize tool formats in context: `FAIL`, `E `, `Error:`, `error •`, `##[error]`, `npm ERR!`, `[cause]:` and similar. Substrings such as `error` inside URLs or package names are not diagnostics. Matching a format does not make a line the cause.
- Keep multi-line explanations intact (for example dependency resolver output of the form "Because … So, because …"). Show a tool's own suggested fix labeled as the tool's suggestion. Never run it.
- Lower info and warnings by default, but keep them when they explain the failure. Do not drop warnings just because an error exists.

**Grouping and ranking**

- Preserve meaningful identifiers (error codes, test names, paths, versions, expected vs actual). Normalize only proven-variable parts such as timestamps, durations and temp paths. Stripping every number or path would merge different failures.
- Collapse repeats of one signature with a count and original locations. Diagnostic codes are a grouping hint, not proof of a shared cause. Group conservatively across matrix legs and runs, always with a path back to the raw text.
- Rank by: belongs to the failed step; structured diagnostic; specific message or file location; consistent with repetition and ordering of related candidates. Generic summaries and bare exit codes rank after specific evidence.
- Early errors, setup errors, missing generated files and dependency resolution errors can be more useful than repeated downstream errors. Order alone, or "all tests failed", never proves causation: shared setup or cascade is presented only as a **guess**, next to its raw evidence.
- A line that also appears in the same job's last passing run may be noise. Use this only when a passing run is available, never remove a real cause just because it also appeared before, and weigh the extra API cost, permissions and data scope.
- If candidates cannot be told apart, do not invent a primary cause: show the failure state, available raw text and limits. The UI shows one primary and at most two secondary candidates, plus the count and location of the rest. JSON includes the output budget and truncation.

### 9.4 Evidence strength: saying "this looks like it" honestly

Relay separates evidence from guesses about cause. Users want to know where to look first, so each primary candidate carries an **evidence strength** and a reason. This describes how direct and complete the evidence is under these rules. It is not the probability that the cause is right, and not a measured accuracy. Until calibrated, never display numbers such as "85%".

- **High:** the line is precisely tied to the failed step, and that step's tool states a specific diagnostic (for example an analyzer error with code and file position). Still not a confirmed root cause.
- **Medium:** the failed step's log has relevant candidates, but causation must be inferred, or several candidates compete. An earlier error followed by repeated timeouts is supporting evidence only.
- **Low:** uncertain step mapping, partial log, or only a generic failure and exit code. State the gaps and alternatives.
- **Unknown:** no log, or not enough information to tell candidates apart. Show the failure state; do not fabricate a cause.

Truncated logs or unknown step mapping never earn High. Tune these rules on real fixtures before treating them as shipped behavior.

Example (failed CI #30 above; its shape is reproduced in the synthetic `sample-ci30-jest-mongo` fixture):

```text
Failed step:      API › Test                          observed
Likely cause:     MongoServerSelectionError           guess
Evidence:         medium
Why:              connection error, then repeated timeouts in the failed step
Limits:           not confirmed as the root cause of the test failures
```

JSON exposes observed state, cause candidate (may be absent), evidence strength, reason, source and limits as separate fields. It is never an approval to auto-fix or rerun.

### 9.5 Real samples (private app repository, 2026-11-26)

- **CI #30, API Test:** `MongoServerSelectionError: Missing required sub-document 'driver' in the client metadata document`, followed by many Mongoose timeouts and test failures (4 suites, 35 tests). Primary: the connection error. Secondary: the failure summary and repeated timeouts. "Shared root cause" stays a guess. The separate "CI result" aggregate message ranks below the real failing job.
- **Flutter dependency install:** a keyword-light line such as `Cannot do --enforce-lockfile without an existing pubspec.lock` outranks `Failed to update packages`. The tool's suggested fix is labeled as the tool's suggestion.
- **Flutter analyze:** `error •` diagnostics with file position come first. When missing generated files appear alongside many "undefined" errors, the missing files are a possible cause, presented as a guess.
- **Dependabot:** package names containing `error`, and `Failed to parse GITHUB_REGISTRIES_PROXY` (also present in a passing run), are not causes. Without a specific cause in the log, show the observed failure summary and the details page; the cause stays unknown until checked.

The first three samples are also where the benchmarked tools' excerpts missed the explaining line, so they are the first fixtures.

### 9.6 Validation and limits

- Based on 13 failed and 2 passing runs from one private app repository. Several are repeats of the same failure type, so this is not 13 independent cases or an accuracy statistic.
- Covers Jest, Flutter/Dart, pub and Dependabot. pytest, Go, Gradle, large matrices, retries and other repositories are not yet covered.
- Build sanitized real-log fixtures labeled by a human with the expected primary candidate, acceptable alternatives, evidence range and uncertainty. Include negatives and edge cases: passing logs, substring false positives, aggregator jobs, multiple independent failures, missing or truncated logs. The fixtures published in this repository are synthetic reproductions of those shapes in a fictional `acme/notes` repository (see `internal/evidence/testdata/README.md`).
- After implementation, measure separately: primary evidence fitness, false causal claims, wrongly merged or missed failures, and correct "unknown" calls. Never send real user or organization data anywhere.

## 10. Acceptance criteria

Core criterion:

> With valid auth, access and available logs, running `gh relay` shows the current failure evidence with zero extra clicks and zero extra keystrokes.

Required scenarios:

- HEAD failed: evidence appears without picking a run, job or step.
- HEAD passed after an earlier failure: shows the pass, never the old failure.
- Several workflows on HEAD: all summarized, none silently dropped.
- Same-signature matrix failures: one group, each job's evidence still reachable.
- Different signatures: never merged.
- Running → failed: the screen updates without re-running the command.
- Completed step logs in a running job appear before the job finishes; a running step without a log is labeled "not available yet".
- An error marker in an earlier non-failed step plus a later failed step: the failed step's evidence is primary, not the first marker.
- Step log unavailable: job log and run ZIP fallbacks are tried in order; partial, incomplete or unmapped logs are flagged.
- Redirect downloads never forward GitHub auth headers to the redirect host; expired links are re-requested.
- Missing, deleted or forbidden logs: state and limits are shown, never mistaken for success.
- A failing non-Actions check on HEAD is visible on the first screen.
- Long log search stays responsive and states the searched range and truncation.
- 80×24 terminal: verdict and evidence first, everything else reachable, no broken layout.
- JSON: parseable, no ANSI or spinners, never waits for input.
- On the benchmark samples (CI #30, #9, #6), the primary evidence is the explaining line identified in the benchmark.

Measures:

- Extra inputs, time from command to first useful evidence, and whether the right target was chosen.
- Time and misreads to find the same failure versus the GitHub web UI and versus gh-hound and gh-enhance, on the same real failures.
- Network/API wait measured separately from local processing. No second-level performance promises before measuring.
- Five early users on real failures, through consented observation and interviews, not telemetry.

## 11. Plan and scope

### Holiday plan (Fri 11/27 – Sun 11/29, target, not a commitment)

1. **Benchmark (done 2026-11-26):** gh-hound and gh-enhance tested on real failures from a private app repository. The wedge holds (Section 4).
2. **Engine (Fri–Sat):** repository and HEAD targeting, run/job/step fetch, failed-step log fetch with fallbacks, evidence v0 on sanitized fixtures (starting with the benchmark samples), the JSON contract.
3. **TUI (Sat–Sun):** the zero-input first screen, in-progress refresh, signature groups, search, 80×24 layout.
4. **Dogfood (Sun):** daily use on the author's own repositories, README and agent guide in English.

### v0.1 includes

- Read-only GitHub queries through the existing `gh` login.
- Repository and HEAD detection; run, job and step state; non-Actions check summary.
- Evidence extraction, ranking, strength labels and search over available logs.
- Conservative failure signature grouping.
- The zero-input TUI, `--brief` text and `--json` output.
- Handling for auth, permission, SSO, network and partial-data errors.
- An installable `gh` extension build and reproducible tests.

### v0.1 excludes

- Browser extension, web SaaS, separate accounts or OAuth servers.
- Rerun, cancel, dispatch, code changes.
- Unverified live log streaming.
- AI root-cause claims, auto-fix, external model calls.
- Flake verdicts without history, regression bisection.
- Dashboards, metrics, cache or runner management, artifacts, approvals, MCP server.

### Tech direction (to validate)

- Go single binary, distributed as a precompiled `gh` extension ([gh extension create](https://cli.github.com/manual/gh_extension_create)).
- Cobra for the CLI; Bubble Tea, Bubbles and Lip Gloss for the TUI; go-gh for GitHub access and auth.
- One fetch-and-normalize core with separate TUI, text and JSON renderers.
- Minimal local cache. No SQLite until long-term history is actually needed.

### The filter for new features

- Does it reduce the actions needed to reach the first piece of evidence?
- Does it make the current context more accurate?
- Does it keep evidence and guesses separate?
- Do humans and agents get the same answer?
- Is it something the existing tools do not already do well?

If the answer to all of these is no, it does not go into the MVP. The goal is not to move all of GitHub Actions into the terminal. It is to remove the round trips spent finding a failure.

## 12. Next feature: "Did I break it?" (attribution verdict)

Status (2026-11-29): the engine for `NEW` / `ALSO_ON_BASE` / `UNKNOWN`, `--brief` and JSON `0.2` is merged but not released. `FLAKY` (high: same-commit attempt or run) is built and unreleased; the TUI chip and the `c` range view are built and unreleased; the medium alternation signal is not built yet. PM decision 2026-11-29. Target release: v0.2.

### 12.1 Problem

Relay answers *where* CI failed. The next question every developer asks is *whose failure is it*: did my change break it, was it already broken on the base branch, or is it flaky? Today they answer that by opening older runs and diffing by eye. The v0.1 evidence card even says so: `not compared with the last successful run yet`. None of the benchmarked tools (gh-hound, gh-enhance) answer this.

### 12.2 Verdict classes

Computed per failed job (matrix leg), then rolled up to the run. Exactly one class per job:

| Class | Meaning | Main signal |
| --- | --- | --- |
| `NEW` | The matching job passed on the verified relevant base and failed at the inspected head | Verified base pass; this observation alone does not prove causality |
| `ALSO_ON_BASE` | The base branch already fails this job | Latest *executed* run of the job on the base branch failed (same signature = stronger) |
| `FLAKY` | Same job passes and fails without a code change | Same head SHA has both a failed and a passed attempt or run of the job |
| `UNKNOWN` | No usable baseline | No executed baseline in the window, new workflow/job, or base untested |

The class carries a strength (`high` / `medium` / `low`) and reasons, using the same honesty rules as evidence strength (Section 9.4): strength is not a probability, and every class shows *why*.

### 12.3 Baseline rules

- **Base branch:** the open PR's base for the current branch; otherwise the repository default branch. On the default branch itself, the baseline is the same branch's history.
- **Same workflow, same job:** match by workflow ID and normalized job name (matrix values included). Aggregator jobs (`CI result`-style, Section 9.3) are never classified on their own.
- **Executed, not just green:** a run whose job was `skipped` by a path filter is not a baseline for that job. Real case (private app repository; reproduced in the synthetic `sample-ci30` attribution fixture): on `main`, the last green CI run (#26) skipped the API job; the real API baseline is CI #24, which ran and passed. Using the latest green run would silently compare against nothing.
- **Window:** look back at most 20 completed runs of the workflow per branch, newest first; stop at the first executed run of each failed job.
- **Untested base (PM decision 2026-11-29):** when the relevant base job was not verified at the relevant base commit, return `UNKNOWN` and expose the last executed baseline as historical context. Never infer that an intervening skipped or unobserved commit passed, and do not imply the PR caused the failure.

### 12.4 Signals per class

- `NEW`: the same job passed on the verified relevant base commit B and failed at HEAD, with ancestry verified. Show the comparison range B..HEAD and its limitations. A matching file or directory may be useful context, never proof of cause; do not increase strength solely for path overlap.
  - Real case: CI #30 fails API › Test. The API job last passed on `main` at CI #24; CI #26 skipped it. GitHub compare CI #24...CI #30 HEAD contains 5 commits. Intervening base changes are unverified; expected verdict is `UNKNOWN`, with CI #24 as historical context. A package-file match alone is not proof of cause.
- `ALSO_ON_BASE`: the base's latest executed run of the job failed. **High** when its primary evidence signature equals ours (requires one extra failed-step log fetch from the base run); medium when it failed differently, and then say "base fails too, with a different error".
- `FLAKY`: **high** when the same head SHA has a failed and a passed attempt/run of the job (rerun history); medium when the same signature alternates pass/fail across the window with no changed files in the job's paths. Never call a single failure flaky.
  - Built: same-commit attempt (high) and same-commit `push` / `schedule` run (high; `workflow_dispatch` involved is medium because inputs may differ). Pull request runs are not compared with each other because they test merge commits. `FLAKY` wins over the base comparison, which stays as context.
  - Not built: the cross-commit alternation signal. It needs one log per run in the window to compare signatures, and GitHub does not expose a job's path filters, so "no changed files in the job's paths" cannot be checked safely within budget.
- On the default branch: report the red streak instead: `failing since CI #41 (a1b2c3d), 3 runs`, with the first bad commit range.

### 12.5 UX

- **Zero input stays intact.** The first screen renders evidence as today; attribution loads asynchronously and fills a chip in the evidence card: `NEW SINCE VERIFIED BASE · CI #24`, `ALSO FAILING ON main · CI #41 · same error`, `FLAKY · passed on attempt 2`, or `UNKNOWN · base untested since CI #24`. While loading: `checking history…`. Failure to load never blocks or hides evidence.
- `c` opens the compared commit range (subjects, authors, files touching the evidence path first). The footer shows `c` only when a range exists.
- `--brief`: one line per failed job plus indented context. Output for that CI #30 case (SHA from the synthetic fixture):

  ```text
  attribution: UNKNOWN [unknown] API (lint, build, test): The relevant base commit could not be verified; the older run is context only.
    base unverified count unavailable: relevant base or executed baseline is unavailable
    last comparable base job: CI #24 on main (71096ff, success)
  attribution limit: PR base commit could not be verified; historical main runs are context only.
  ```
- JSON (schema `0.2` by default): a top-level `attribution[]`, one entry per analyzed failed run, with `run_id`, `summary` (conservative run-level rollup), `jobs[]` (`job`, `decision`) and `limits[]`. Each `decision` has `class`, `strength`, `reasons[]`, `baseline` (`run_id`, `run_number`, `sha`, `branch`, `job`, `conclusion`; only runs where the job executed qualify, so there is no `executed` flag), `range` (`base_sha`, `head_sha`, `status`, `ahead_by`, `behind_by`, `commits[]`, `complete`, `files`, `files_complete`, `files_in_evidence`, `files_in_evidence_complete`), `red_streak` (default branch only), `base_untested_commits` (integer or `null`) and `base_untested_reason`. PM decision 2026-11-29: no external consumers depend on `0.1`; no legacy mode is required and strict 0.1 consumers must migrate. `explain <run-id> --json` includes it. Output budgets may omit `range.commits`, `range.files` and `range.files_in_evidence`, and say so in `budget.omitted`.

The count `base_untested_commits` means matching jobs not verified by Relay's
bounded scan on commits between the executed baseline and the verified base;
it does not assert that CI never ran. It is `null` with a reason when the base,
comparison or evidence is insufficient, not zero. `files_in_evidence` is a
contextual match against selected evidence and can be incomplete; it never
proves causality. A separate `files_in_evidence_complete` flag reports coverage.

### 12.6 API budget and safety

- Extra calls per failed run, all conditional (ETag) and cached for the session: base workflow runs list (1 per branch), jobs of up to 2 candidate baseline runs, `compare` (1), PR lookup for the branch (1), and only for `ALSO_ON_BASE` same-signature checks one failed-step log of the base run. Target: ≤ 6 extra requests, no extra log download unless needed. Flaky checks have their own cap of 3 (earlier attempts, same-commit runs list, one sibling job listing) and are made only when a retry or a same-commit `push` / `dispatch` / `schedule` run can exist, so a first-attempt PR run spends nothing extra.
- Read-only, same auth as today, same redirect rules (Section 8.4). Commit messages and file names are untrusted text: sanitized like logs.

### 12.7 Edge cases

Fork PRs (when cross-repository workflow identity cannot be safely matched, return `UNKNOWN`), renamed jobs or matrix changes (no match → `UNKNOWN` with reason), workflow added in this branch (`UNKNOWN: new workflow`), force-pushed branches (range from merge-base), cancelled baselines (skip), base commits with `[skip ci]` (counted in `base_untested_commits` when the bounded comparison is complete and ancestral; otherwise `null` with a reason, never `0`), runs older than the 90-day log retention (signature comparison unavailable, class still possible from job conclusions).

### 12.8 Non-goals

- No `git bisect`, no reruns to confirm flakiness, no blame by person (show authors of the range, never "X broke it").
- No cross-workflow correlation in v0.2.

### 12.9 Success criteria

- The CI #30 case is `UNKNOWN` when the relevant base job is unverified; show CI #24 as historical context, not skipped CI #26. The CI #24-to-HEAD range contains 5 commits, not 4. *Verified (recorded fixture + live).*
- A throwaway gh-relay branch that breaks a test classifies `NEW`; the same failure merged to a throwaway base classifies `ALSO_ON_BASE` (same signature). *Verified live.*
- A fixture with a failed and a passed attempt on one SHA classifies `FLAKY` (high); a single failure never does. *Verified in fixtures; live check recorded in the flaky task.*
- First screen time unchanged (attribution async); ≤ 6 extra API requests per failed run measured in tests.
- JSON `0.2` golden files; the version bump is intentional and strict 0.1 consumers must migrate.

### 12.10 Plan (one PR per task)

1. Attribution engine + `--brief` / JSON `0.2` (baseline resolution, job matching, `NEW` / `ALSO_ON_BASE` / `UNKNOWN`, range and evidence-path match). *Done.*
2. TUI: async attribution chip, `c` commit-range view, footer. *Done.*
3. Flaky detection (attempt history and pass/fail alternation) on top of the engine. *Same-commit signals done; alternation deferred.*

## References

- [GitHub job and step log API](https://docs.github.com/en/rest/actions/workflow-jobs)
- [gh run view](https://cli.github.com/manual/gh_run_view)
- [gh auth token](https://cli.github.com/manual/gh_auth_token)
