#!/bin/sh
# test.sh: what Dockerfile.test runs (make test). No network is needed: the tests use the fixtures and the fake unit. It
# checks the format and go vet in the three modules, runs the SDK's tests with the race detector and asks for every
# statement to be covered, and runs the examples with the code of the documents, and the tools.
set -eu
cd "$(dirname "$0")/.."
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
  echo "gofmt -l: these files need gofmt -w:"
  echo "$unformatted"
  exit 1
fi
go vet ./...
(cd examples && go vet ./...)
(cd tools && go vet ./...)
go test -race -count=1 -timeout 30m -covermode=atomic -coverpkg=./... -coverprofile=cover.out -p 4 ./...
sh scripts/coverage-check.sh cover.out
(cd examples && go test -count=1 ./...)
(cd tools && go test -count=1 ./...)
echo "tests: pass (format, vet, race detector, every statement covered, golden files equal, examples and documents run)"
