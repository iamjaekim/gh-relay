# TUI collection performance: selected run first

The slow path was orchestration, not measured Go CPU saturation. Previously the
TUI called the CLI collector (up to three failed runs, sequentially), then listed
the jobs again, discarded the analysis logs, and downloaded them again when the
user opened the log view. A 15-second refresh repeated collection.

## Changes

- Resolve the current commit/checks without collecting other runs' logs.
- Collect the selected run (the first failure on initial load), return that
  snapshot, then deliver detail for the first three runs one at a time in the
  background. Other runs load when selected.
- Fetch failure logs with at most four concurrent tasks, in stable job/step
  output order. The TUI loads at most 12 failure-log tasks per run. Every omitted
  step has an explicit safety-cap gap. The complete job list remains visible;
  open GitHub for omitted logs. Opening an omitted job points to its gap, never
  silently to another job's evidence.
- Coalesce shared job/archive fallback downloads within one collection. The
  coalescer is collection-local, with 32 MiB reuse accounting; in-flight results
  and the logs themselves are additional memory. No credentials, signed URLs or
  logs are persisted to disk by these caches.
- Cache completed attempts in the TUI session only (8 runs, 16 MiB estimated
  data accounting). This is not an RSS limit. Oversized, running, partial-log,
  missing-log and failed requests are not cached. Cache keys include host,
  repository, run ID, attempt, status and conclusion. A new attempt is fresh.
- Keep analysis logs and completed evidence, reuse folded/searchable rows, and
  open the log without another current-attempt download. Previous-attempt
  comparisons remain asynchronous when needed.
- Reject detail messages from older snapshots and log replies from old attempts.
- Do not fetch successful-step tails on the first-evidence path. Running failed
  steps still appear once their log is available.

`--json`, `--brief` and `logs` retain their existing schema and full collection
semantics. Parallelism and the 12-task cap are opt-in TUI settings, not new CLI
output truncation.

## Measurements

Linux home server, Go 1.27.4. Baseline: main `473c6e2`. Small samples,
not p50/p95 estimates, and not measurements of the owner's Mac or target large
repository. Network timings fluctuate.

### Real historical failed CI run (5 jobs)

Private run details and its logs are intentionally omitted from this public note.
Same run, same host, using the TUI collection functions with live GitHub APIs.
Each cold sample used a new session; refresh samples reused that session.

| Measurement | Before | After |
| --- | --- | --- |
| First evidence, sample 1 | 2.348 s | 1.569 s |
| First evidence, sample 2 | 1.743 s | 1.186 s |
| Next same-session refresh | repeated full collection | 0.583 s / 0.573 s |
| Logs retained for the viewer | 0 | 2 |

A separate real 80x24 PTY run of the updated binary showed first evidence at
1.503 s and the log view within 0.066 s of Enter (includes a 50 ms polling
interval; not a microbenchmark). Arrow/Enter/left/help/Esc/q worked; exit 0.
A 120x40 offline demo PTY run also passed.

### Controlled multi-workflow fixture

Three failed runs, eight failed jobs per run, one failed step each. Metadata
lookups were in-memory, with 50 ms simulated latency per raw log request. The
old `loadTUI` function was taken from `473c6e2` and executed against the same
fixtures as the new loader.

| Measurement | Before | After |
| --- | --- | --- |
| Time to first evidence snapshot | 1.205 s | 0.102 s |
| Raw downloads before first snapshot | 24 | 8 |
| Runs detailed before first snapshot | 3 | 1 |
| Raw downloads on next same-session refresh | full collection again | 0 additional |

The other two runs still cost requests when prefetched. This is earlier useful
output, not a claim that all 24 logs finish in 102 ms. The synthetic result
isolates orchestration; it is not a general 12x speed claim.

## Regression coverage

`go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`.
Relevant tests cover:

- selected-run-only first snapshot, refresh reuse, and on-demand selection;
- progressive delivery and rejecting stale messages;
- distinct retry attempts, running/error invalidation and oversized entries;
- retained log rows, no network call on Enter, and stale log replies;
- capped jobs opening their own gap rather than another job's evidence;
- worker limits, stable output order, visible caps and fallback coalescing;
- unchanged full collection when the TUI options are not enabled.

Native macOS and the owner's specific large repository remain unverified.
