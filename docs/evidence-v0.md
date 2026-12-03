# Evidence selection v0 results (2026-11-26)

Rules: [PRD 9.3](PRD.md#93-evidence-selection-rules-v0-design-not-yet-validated). Code: `internal/evidence`. Fixtures: `internal/evidence/testdata`. The CI and Dependabot rows were labeled on real logs from a private app repository; the published `sample-*` fixtures are synthetic reproductions of the same shapes in a fictional `acme/notes` repository.

## Labeled fixtures (all pass)

| Fixture | Primary evidence Relay picks | Strength | Notes |
|---|---|---|---|
| CI #30 Jest + Mongo | `MongoServerSelectionError: Missing required sub-document 'driver' …` | medium | First error; every test failed (35/35) so a shared setup error ranks first; 23× Mongoose timeouts and 4× `TypeError` ranked as consequences. gh-hound v0.11.0 showed lint errors from a non-failed step. |
| CI #9 pub lockfile | ``Cannot do `--enforce-lockfile` without an existing `pubspec.lock`.`` | high | Tool's own message before exit; tool hint kept separately. gh-hound missed it. |
| CI #6 analyzer | `error • The type 'dynamic' used in the 'for' loop must implement 'Iterable' • …sync_service.dart:61:34` | high | One error among 45 infos/warnings. gh-hound missed it. |
| CI #1, #2 pub solve | `So, because notes_app depends on both build_runner ^2.4.13 and freezed ^3.2.3, version solving failed.` | high | Conclusion of the explanation block; "Try upgrading" lines become tool hints. |
| CI #3 analyzer cascade | `… Target of URI doesn't exist: '…note_model.freezed.dart' … uri_does_not_exist` | medium | 230+ errors; missing generated files ranked above follow-on `undefined_*` errors (heuristic, so medium). |
| CI #4 build_runner | `E Failed to compile build script. Check builder definitions …` | high | Only tool error in the step. |
| CI #5 build_runner | `E 'dart compile' does not support build hooks, use 'dart build' instead.` | medium | Specific cause one line above the generic error; two tool errors, so medium. |
| Dependabot #123 | `Dependabot encountered an error performing the update` | low | Details are on the Dependabot page; Relay links it instead of guessing. Package names like `error-ex` are ignored. |
| CI #31 (passing) | none | unknown | No failed steps. |
| Relay CI #4 (go test, dogfood) | `zz_dogfood_failure_test.go:10: dogfood: verdict count = 1, want 2` | high | Relay's own CI with an intentional failure. Before the go test recognizer, v0 picked an `ok  <pkg>` line (low). |

In every CI fixture the `CI result` summary job is demoted: it has no diagnostics of its own.

## Unlabeled spot checks on public repos

Not ground truth; read the logs before trusting these.

- `cli/cli` failed PR runs with **zero jobs**: Relay now says the run likely failed before any job started instead of "no failed steps".
- `microsoft/vscode` PR run: the `PR Gate` job ("linux-tests did not succeed") is now demoted and evidence comes from the integration test job. Whether the chosen `Error: Trying to add a disposable …` line is the real cause is unverified (medium).
- `home-assistant/core`: picks pytest's `FAILED tests/…::test_all_entities - AssertionError` (medium).

## Known gaps

- No comparison with the last successful run yet (baseline demotion).
- Recognizers cover Jest, pytest summaries, Dart analyzer/pub/build_runner, tsc/gcc/go-style diagnostics, npm, exceptions and GitHub annotations. Go test, Gradle, Rust and others fall back to generic rules.
- Scores are hand-tuned on 10 fixtures, nine of them shaped after one private repository.
