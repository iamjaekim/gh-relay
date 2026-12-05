# Agent output contract 0.2

`gh relay --json` and `gh relay explain <run-id> --json` return the same
versioned object. They never prompt. Successful stdout is exactly one UTF-8 JSON
document plus a newline, with no ANSI, progress or diagnostic text. Failures
before output write only to stderr. A broken pipe is an I/O error and may leave
partial output, so consumers must check exit status and JSON validity.

The model definitions in `internal/model/model.go`, the `Output` struct in
`internal/cli/cli.go`, and fixture goldens in `internal/cli/testdata/output` are
the authoritative field/type reference. Additive optional fields are compatible;
removing fields or changing their types/meaning requires a schema version bump.
Consumers must ignore unknown fields. This is a pre-v1 contract.

## Envelope

| Key | Type | Meaning |
| --- | --- | --- |
| `schema_version` | string | Exactly `"0.2"` for this contract |
| `demo` | optional boolean | `true` only for `--demo`: all CI results, evidence and history are synthetic; never treat them as real repository observations |
| `target` | object | `host`, `owner`, `repo`, `sha`, optional `branch`, `source`, `local` |
| `verdict` | string | `failed`, `running`, `passed`, `needs_approval`, `no_run`, `unknown` |
| `runs` | array of Run | Current commit's relevant latest-attempt workflows |
| `unrelated_runs` | array of Run | Same SHA, unrelated triggers; not counted in verdict |
| `other_checks` | array of Check | Non-Actions checks, state and link; `required: null` means unknown |
| `history` | optional Run | An older run, never the current verdict |
| `notes` | array of string | Targeting notes such as dirty, unpushed, skip-CI |
| `evidence` | array of RunEvidence | Ranked diagnostics for up to three failed runs |
| `limits` | array of string | Engine-level limits, including failed runs not analyzed |
| `budget` | object | Serialization limits and exact omitted field paths |

When the target has no Actions run and is the merge commit of a merged PR with a distinct head, optional `merged_pr_checks` provides the PR `number`, `head_sha`, and `checks` (including Actions). It flags an observed skip marker with `skip_ci` and a partial check lookup with `checks_incomplete`. This is context only, never part of `runs`, `other_checks`, or `verdict`.

`local` contains booleans `in_repo`, `detached`, `dirty`, `unpushed`, `skip_ci`,
plus optional strings `branch` and `head_sha`. `source` is `local_head`,
`branch`, `default_branch`, or `run_id`. Explicit `--run` / `explain` wins.
PR selection adds `source: "pull_request_head"` and optional numeric
`target.pr_number`. `sha` is the requested PR's exact HEAD; owner/repo remain
the base repository that owns the returned Actions run IDs. These fields are
additive in schema 0.2. Default invocations do not emit `pr_number`. Fork-source
runs and synthetic merge checks are not substituted; see README PR-mode limits.

The offline `--demo` mode instead uses `source: "demo"` and the optional top-level
`demo: true` marker. This additive mode is available in v0.2.2 and later; it is
absent from v0.2.1. It bypasses local repository, authentication and API lookups; synthetic
IDs and SHAs must not be used to query GitHub. Demo is root-command-only and
rejects live selectors and `--exit-status`. Its simulated failed verdict exits
0 on success, not 10. Budgeting preserves the JSON demo marker or writes no
output if required fields cannot fit. Brief output is also visibly labeled.

A Run contains numeric `id` (API ID), `run_number` (display number), `attempt`,
strings `workflow`, `event`, `status`, optional `conclusion`, `head_sha`, optional
`head_branch`, `url`, and `created_at` (RFC3339 timestamp). A running run has no
conclusion yet. The verdict is resolved over all current checks, not just the
failed runs that fit the evidence-fetch cap.

A Check contains strings `name`, `source` (`check_run` or `status`), optional
`app`, `state`, optional `url`, and nullable boolean `required`. External logs
are not fetched. `required: null` must never be interpreted as false.

## Attribution (0.2)

For failed runs the optional `attribution` array contains `{run_id, jobs, limits}`.
Each run includes a conservative `summary` decision: mixed job classes produce `UNKNOWN`. Each job includes `{job, decision}`. A decision has `class` (`NEW`,
`ALSO_ON_BASE`, `FLAKY`, `UNKNOWN`), `strength`, `reasons`, an optional `baseline`
(run ID, run number, SHA, branch, job, conclusion) and optional comparison
`range` (`base_sha`, `head_sha`, `status`, `ahead_by`, `behind_by`, `commits`,
`complete`, `files`, `files_complete`). A default-branch job may also have an observational `red_streak` whose `boundary_observed` is false when the scan cannot find a prior pass. A prior pass is context only if the matching job wasn't verified
at the relevant base commit. Path matches do not prove causation.

`FLAKY` means the same job both passed and failed **on the same commit**, and it
takes precedence over the base comparison (which stays attached as context in
`baseline`, `range` and the trailing reason). The decision then carries `flaky`:
`{source, run_id, run_number, attempt, event, conclusion}`. `source: "attempt"`
is an earlier attempt of the same run (re-runs keep the original SHA), always
`high`. `source: "run"` is another completed, successful run of the same workflow
on the same head SHA; only `push`, `workflow_dispatch` and `schedule` runs are
compared, because pull request runs test merge commits. It is `high`, or
`medium` when a manual dispatch is involved (inputs may differ). Duplicate job
names, truncated job listings, skipped jobs and a single failure never produce
`FLAKY`. Flaky checks use at most 3 extra requests, separate from the 6 used for
the base comparison, and only when a retry or a same-commit run can exist; a
failed history request is reported in `limits`, never as a verdict. Pass/fail
alternation across different commits is not classified yet.

`range.files_in_evidence` is the list of changed files referenced by the
selected primary/supporting evidence for that job. It is context, never a cause.
Absolute paths require an unambiguous suffix in a complete changed-file list;
partial lists can only match an exact repository-relative path. The accompanying
`files_in_evidence_complete` is true only for full selected-evidence coverage and
a complete changed-file list. It is not a search of every line of every log.

`base_untested_commits` is an integer counting commits between the executed
baseline and the verified relevant base whose matching job was **not verified in
Relay's bounded scan**, not a claim that CI never ran. The PR/head-only commits
are excluded. `null` with `base_untested_reason` means the base, baseline,
ancestry, comparison or request budget did not permit a reliable count; it must
never be interpreted as zero. A verified baseline identical to the base yields
zero. `UNKNOWN` remains the verdict when the base job itself is unverified.

A bounded scan, unavailable or ambiguous PR, unsupported fork, missing jobs,
permissions, limits, and an incomplete compare are explicitly signalled. No
matching job is not evidence of a pass. When signature comparison is possible,
one base step log is fetched; otherwise the difference or missing comparison is
reported without claiming a matching failure. A comparison `complete: false`
means the commit listing is partial, including when the output budget trims it.

`0.2` is the default and intentionally changes `schema_version` from `0.1`.
PM confirmed no existing external consumers require a legacy mode. Parsers
that reject `0.2` must migrate. The TUI shows the same decision as a chip in the evidence card, loaded after the first screen, and `c` opens the compared range.

## Evidence

A RunEvidence contains numeric `run_id`, strings `workflow` and `url`, an
`evidence` object, and optional string `error` (jobs/log fetch failed).

Evidence has nullable object `primary`; arrays `supporting`, `groups`, `demoted`,
`tool_hints`, `external`, `limits`; string `strength` (`high`, `medium`, `low`,
`unknown`), `reason`, `coverage` (`full`, `partial`, `none`); and numeric
`other_candidates`. Some empty nested collections serialize as `null` rather
than `[]`; accept both as empty. Neither is proof of success: use verdict,
primary, error, coverage and limits to interpret the result.

A Candidate contains numeric `job_id`, string `job`, optional numeric `step`,
optional string `step_name`, `source` (`step`, `job`, `run_zip`), numeric `line`
(1-based within that source), string `text`, optional string array `context`,
string `kind`, numeric `count`, and string array `reasons`. A missing step means
no precise step identity is available. Do not invent file/line mappings from a
job-level fallback. Primary text is raw evidence after control-code sanitization,
not a verified causal claim. Group entries contain `text` and string-array
`jobs`; demotion entries contain `job` and `reason`.

No logs is not a successful check. `primary: null`, `strength: "unknown"`,
`coverage: "none"` and `limits` explicitly describe unavailable evidence. The
three-run analysis cap is exposed at top-level `limits`, not silently hidden.

## Budgets

- `--max-lines` defaults to 200. It bounds **serialized physical output lines**,
  not original log line numbers. `--max-lines 1` is valid compact JSON.
- `--max-bytes` defaults to 65536 and bounds the whole output in UTF-8 bytes,
  including the final newline. Both values must be positive.
- `budget` has numeric `max_lines`, `max_bytes`; booleans `truncated`, `compacted`;
  and string-array `omitted` (paths relative to the response root).
- JSON first uses indentation, then compacts without data loss. `compacted`
  alone does not mean information was lost.
- If still too large, discard optional candidate context/supporting evidence,
  groups/tool hints, unrelated runs/history, secondary runs' evidence, then
  run-list details, in that order. Every actual omission sets `truncated: true`
  and adds its path to `omitted`. The top-level verdict is unchanged. Log
  `coverage` describes fetching, not serialization; budget loss is separate.
- The target, verdict, first primary evidence text, evidence strength, reason,
  limits, and external check summary are never cut just to fit. If these cannot
  fit, exit 2 with **empty stdout**, telling the caller to increase the budget.
  A very long single primary line can therefore exceed a small requested budget.
- Plain text (`--brief` and non-JSON output, including `logs`) is bounded on
  whole lines with an explicit truncation marker; it never splits UTF-8.
  `logs --json`, `--brief` and `--exit-status` are rejected: use `explain` instead.

## Exit codes

| Code | Default | With `--exit-status` |
| --- | --- | --- |
| 0 | Lookup/output succeeded, regardless of CI result | Current CI passed |
| 1 | Lookup, network, internal or output I/O error | Same |
| 2 | Invalid arguments or budget too small | Same |
| 4 | Missing GitHub authentication | Same |
| 10 | Not used | Current verdict failed |
| 11 | Not used | Running or waiting for approval |
| 12 | Not used | No run or unknown verdict |

Nonzero CI-result exits still emit the full valid response, with no fabricated
error on stderr. Lookup failures are distinct from a successfully observed red
CI. A failed log fetch may appear as an `evidence[].error` inside an otherwise
successful lookup: inspect coverage and limits, not just exit code.
