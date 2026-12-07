# Testing

`make test` builds an image (Go 1.27.4, pinned by its digest) and runs everything in it with no network:

| Step | What |
|---|---|
| `gofmt`, `go vet` | format and common mistakes, in the three modules (the SDK, `examples/`, `tools/`) |
| `go test -race` | all tests with the race detector, and every statement of the SDK covered |
| `examples/` | every example, and every code block of the README and the tutorials, against the fake unit |
| `tools/` | the program that compares the languages |

| Tests | What they check |
|---|---|
| `golden_test.go`, `replies_test.go` | every recording, reply and damaged file of `fixtures/` gives its golden texts and data |
| `flows_test.go`, `replayvectors_test.go` | the flows: what is asked for, waited and given; and calls on recordings, by `Replay` and by `Yard` |
| `vectors_test.go` | the small vectors: numbers, words, times, event streams, descriptions |
| `inputs_test.go`, `outdoorstest/inputs_test.go` | the input vectors: addresses in messages, recording addresses, headers, the fake unit's answers |
| `package_test.go` | the public names, options, words and codes are those of the contract |
| `examples/pages` | the code of the README and the tutorials is run, and prints what the pages say |
| the others | one part of the SDK each |

Coverage is counted exactly (`scripts/coverage-check.sh`): no statement may be left out, and nothing is excluded.

The fixtures are made by the maintainers' tools (not published) and copied here. `MANIFEST.json` lists each file with its
sha256, and a test checks that they are the ones listed.

`make test-local` runs the same with your own Go (1.23 or newer). `make lint` adds staticcheck, which it fetches.

The Go files in `examples/pages` are made from the pages. After a change to a page's code, in `examples/`: run
`UPDATE_DOCS=1 go test ./pages`, then `UPDATE_DOCS=1 go test ./pages/...`, which writes what the code prints into the pages.

In `tools/`, `go run ./parity describe <recording>` prints everything a recording says. The same program exists in the
other languages, and prints the same. The test image has it too: `docker run --rm <image> parity describe <recording>`.
