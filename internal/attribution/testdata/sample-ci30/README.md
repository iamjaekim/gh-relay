# Synthetic attribution fixture

A minimized set of GitHub REST responses for a fictional `acme/notes` repository: a failing pull request run (#30), the base
branch push history, the job lists of base runs #24 and #26, and the compare from the last executed base to the PR head.
The API job passed at #24 and was skipped at #26, so the expected verdict is `UNKNOWN` with #24 shown as context.
All IDs, SHAs, names and timestamps are made up. This is not a complete raw API response.
