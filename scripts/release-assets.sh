#!/usr/bin/env bash
# Builds precompiled gh extension assets for a tag into dist/.
# Asset names follow gh's convention: gh-relay-<os>-<arch>[.exe].
# Runs locally (no paid CI). Usage: scripts/release-assets.sh v0.1.0
set -euo pipefail
tag="${1:?usage: $0 <tag>}"
commit="$(git rev-parse --short "$tag^{commit}")"
if [ "$(git rev-parse HEAD)" != "$(git rev-parse "$tag^{commit}")" ]; then
  echo "HEAD is not $tag; check out the tag first" >&2
  exit 1
fi
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "working tree is dirty" >&2
  exit 1
fi
rm -rf dist && mkdir dist
ldflags="-s -w -X github.com/iamjaekim/gh-relay/internal/buildinfo.Version=$tag -X github.com/iamjaekim/gh-relay/internal/buildinfo.Commit=$commit"
for target in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64; do
  os="${target%/*}" arch="${target#*/}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags "$ldflags" -o "dist/gh-relay-$os-$arch" .
done
(cd dist && sha256sum gh-relay-* > checksums.txt)
ls -l dist
