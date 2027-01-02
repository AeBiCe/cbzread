#!/bin/sh
# Runs all tests and says how much of the code they reach, including the windows that
# window_test.go opens. To look at what is missing:
#
#   scripts/coverage.sh && go tool cover -html=coverage.out
set -eu
cd "$(dirname "$0")/.."
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
CBZREAD_TEST_COVER=$dir go test -count=1 -cover -coverpkg=cbzread/... ./... -args -test.gocoverdir="$dir"
go tool covdata textfmt -i="$dir" -o=coverage.out
go tool cover -func=coverage.out | tail -n 1
