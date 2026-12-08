#!/usr/bin/env bash
# Release ObservePilot: run the same checks as CI, create an annotated
# semantic-version tag and push it. Pushing the tag starts the GitHub
# "release" workflow (GoReleaser: binaries, deb/rpm, images, signatures).
#
# Usage:
#   scripts/release.sh v0.2.0              # checks, tag, push
#   scripts/release.sh v0.2.0 --dry-run    # checks only, no tag / push
#   scripts/release.sh v0.2.0 --skip-checks
#
# Options (environment):
#   RELEASE_BRANCH=main     branch releases are cut from
#   RELEASE_REMOTE=origin   remote to push to
set -euo pipefail

usage() { sed -n '2,13p' "$0" | sed 's/^# \{0,1\}//'; exit "${1:-1}"; }

VERSION="${1:-}"
[[ -z "$VERSION" || "$VERSION" == "-h" || "$VERSION" == "--help" ]] && usage 0
shift || true
DRY_RUN=0
SKIP_CHECKS=0
for arg in "$@"; do
  case "$arg" in
    --dry-run) DRY_RUN=1 ;;
    --skip-checks) SKIP_CHECKS=1 ;;
    *) echo "unknown option: $arg" >&2; usage ;;
  esac
done

BRANCH="${RELEASE_BRANCH:-main}"
REMOTE="${RELEASE_REMOTE:-origin}"

step() { printf '\n\033[1;34m==> %s\033[0m\n' "$*"; }
fail() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

cd "$(git rev-parse --show-toplevel)"

step "Validating $VERSION"
[[ "$VERSION" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$ ]] \
  || fail "version must look like v1.2.3 or v1.2.3-rc.1"

current="$(git rev-parse --abbrev-ref HEAD)"
[[ "$current" == "$BRANCH" ]] || fail "releases are cut from '$BRANCH' (current branch: '$current')"
[[ -z "$(git status --porcelain)" ]] || fail "working tree is not clean; commit or stash first"

git fetch --quiet --tags "$REMOTE" "$BRANCH"
local_sha="$(git rev-parse HEAD)"
remote_sha="$(git rev-parse "$REMOTE/$BRANCH")"
[[ "$local_sha" == "$remote_sha" ]] || fail "'$BRANCH' is not in sync with '$REMOTE/$BRANCH' (pull or push first)"

if git rev-parse -q --verify "refs/tags/$VERSION" >/dev/null; then
  fail "tag $VERSION already exists locally"
fi
if git ls-remote --exit-code --tags "$REMOTE" "refs/tags/$VERSION" >/dev/null 2>&1; then
  fail "tag $VERSION already exists on $REMOTE"
fi

last_tag="$(git describe --tags --abbrev=0 2>/dev/null || true)"
echo "previous release: ${last_tag:-none}"

if [[ "$SKIP_CHECKS" -eq 0 ]]; then
  step "gofmt"
  unformatted="$(gofmt -l cmd internal)"
  [[ -z "$unformatted" ]] || { echo "$unformatted"; fail "run gofmt -w cmd internal"; }

  step "go mod tidy"
  cp go.mod /tmp/observepilot-go.mod.bak && cp go.sum /tmp/observepilot-go.sum.bak
  go mod tidy
  if ! git diff --quiet -- go.mod go.sum; then
    cp /tmp/observepilot-go.mod.bak go.mod && cp /tmp/observepilot-go.sum.bak go.sum
    fail "go.mod / go.sum are not tidy; run go mod tidy and commit"
  fi

  step "go vet"
  go vet ./...

  step "golangci-lint"
  command -v golangci-lint >/dev/null || fail "golangci-lint is not installed (go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0)"
  golangci-lint run ./...

  step "go test"
  go test -race -count=1 ./...

  step "build binaries"
  for b in api agent observe; do CGO_ENABLED=0 go build -o /dev/null "./cmd/$b"; done
  for os in linux darwin windows; do
    GOOS=$os GOARCH=amd64 CGO_ENABLED=0 go build -o /dev/null ./cmd/agent ./cmd/observe
  done

  if command -v npm >/dev/null; then
    step "dashboard typecheck + build"
    (cd dashboard && npm ci --no-audit --no-fund && npm run typecheck && npm run build)
  else
    echo "npm not found: dashboard checks skipped (CI still builds the dashboard image)"
  fi

  if command -v goreleaser >/dev/null; then
    step "goreleaser check"
    goreleaser check
  fi
fi

if [[ "$DRY_RUN" -eq 1 ]]; then
  step "Dry run complete"
  echo "would create annotated tag $VERSION at $(git rev-parse --short HEAD) and push it to $REMOTE"
  exit 0
fi

step "Tagging $VERSION"
range="${last_tag:+$last_tag..}HEAD"
{
  echo "$VERSION"
  echo
  git log --no-merges --pretty='- %s' "$range"
} | git tag -a "$VERSION" -F -

step "Pushing $VERSION to $REMOTE"
if ! git push "$REMOTE" "refs/tags/$VERSION"; then
  git tag -d "$VERSION" >/dev/null
  fail "push failed; local tag removed"
fi

repo_url="$(git remote get-url "$REMOTE" | sed -E 's#git@github.com:#https://github.com/#; s#\.git$##')"
step "Done"
echo "release workflow: $repo_url/actions/workflows/release.yml"
echo "release page:     $repo_url/releases/tag/$VERSION"
echo "to undo a failed release: git push --delete $REMOTE $VERSION && git tag -d $VERSION"
