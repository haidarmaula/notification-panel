#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
export GOWORK=off

case "${1:-}" in
  format)
    gofmt_bin="$(go env GOROOT)/bin/gofmt"
    unformatted="$(git ls-files -z -- '*.go' | xargs -0 "$gofmt_bin" -l)"
    if [[ -n "$unformatted" ]]; then
      printf 'Run gofmt on these files:\n%s\n' "$unformatted" >&2
      exit 1
    fi
    ;;
  modules)
    go mod download
    go mod verify
    git diff --exit-code -- go.mod go.sum
    ;;
  build)
    go build -mod=readonly ./...
    ;;
  test)
    go test -mod=readonly -race ./...
    go test -mod=readonly -race scripts/integration-provider.go scripts/integration_provider_test.go
    go test -mod=readonly scripts/fixture-onboarding-mobile.go scripts/fixture_onboarding_mobile_test.go
    go test -mod=readonly scripts/local-dev/setup.go scripts/local-dev/setup_test.go
    python3 -B -m unittest discover -s scripts -p test_local_dev.py
    ;;
  vet)
    go vet -mod=readonly ./...
    ;;
  lint)
    # Pin the linter; new-from-rev keeps unswept code as a baseline.
    tool_dir="$(mktemp -d "${TMPDIR:-/tmp}/hello-ci-tools.XXXXXX")"
    trap 'rm -rf -- "$tool_dir"' EXIT
    GOBIN="$tool_dir" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
    "$tool_dir/golangci-lint" run --build-tags=integration ./...
    ;;
  vuln)
    # Pin the scanner; its vulnerability database remains current at scan time.
    tool_dir="$(mktemp -d "${TMPDIR:-/tmp}/hello-ci-tools.XXXXXX")"
    trap 'rm -rf -- "$tool_dir"' EXIT
    GOBIN="$tool_dir" go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
    "$tool_dir/govulncheck" -test ./...
    ;;
  *)
    printf 'Usage: bash scripts/ci.sh {format|modules|build|test|vet|lint|vuln}\n' >&2
    exit 2
    ;;
esac
