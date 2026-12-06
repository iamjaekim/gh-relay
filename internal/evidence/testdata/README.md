# Evidence fixtures

Each directory holds a recorded run (`run.json`) and the step logs Relay would fetch for it (`logs/<job>_<step>_step.log`).
`labels.json` records the evidence line, strength and hints a human picked for each fixture; `evidence_test.go` checks the extractor against it.

The `sample-*` fixtures are synthetic. They reproduce the shape of real failures (Flutter dependency solving, analyzer cascades,
build_runner, lockfile, Jest with an unreachable MongoDB, and a Dependabot update error) in a fictional `acme/notes` repository
with `web`, `api` and `mobile` projects. Names, paths, IDs, SHAs and timestamps are made up.

`gh-relay-go-test-failure` is a recorded run of Relay's own CI.

`llvm-libc-cmake-oom` is a bounded excerpt (93 lines) of the public step log of
[llvm/llvm-project run 47582660750](https://github.com/llvm/llvm-project/actions/runs/47582660750),
job 145870484493, step 5 "Configure CMake" (Apache-2.0 WITH LLVM-exception). It checks that the
`failed with:` explanation of a CMake error block outranks the long ninja command printed inside it.
