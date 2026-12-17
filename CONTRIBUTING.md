# Contributing

Thank you for helping. tracegap is a Go command-line tool built with the standard library only:
please do not add a dependency, Go or Python.

## Build

Go 1.22 or later:

```sh
go build ./cmd/tracegap
```

## Test

The tests under `tests/` are the specification. A change is right when they pass; they are not
edited to make a change pass.

Before you open a pull request, run:

```sh
gofmt -l .               # must print nothing
go vet ./...             # must be clean
go test -race ./...      # the Go tests
uv sync --frozen         # once: the test harness
uv run pytest -q tests   # builds, vets and tests the Go code, plus the acceptance tests
```

and, for the harness itself:

```sh
uv run ruff check . && uv run ruff format --check . && uv run pyright
```

## Rules

- No code path opens a network connection, and tracegap never writes to its inputs.
- Output is deterministic: the same input gives the same bytes.
- Text from the input is data: it is escaped wherever it is printed.
- Commit subjects read `<type>: <what>`, with a body that says why.

## Reporting a security problem

See [SECURITY.md](SECURITY.md). Please do not open a public issue for it.
