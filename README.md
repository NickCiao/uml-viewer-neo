# umlv

`umlv` turns a Go, TypeScript, Python or Rust repository into one HTML page: the folders and modules
as boxes, their imports as arrows, and a lamp on each box showing how risky its code is to change.

New to the page? [docs/tutorial.md](docs/tutorial.md) walks through a small example.

## Use

    umlv [--metrics] [--mutate] [--serve [--port n]] [--lang go|typescript|python|rust] [--no-open] [repo]

`umlv ~/code/some-repo` scans the repo and opens `.umlv/index.html`. A repo with more than one
language, say Go with a `web/` folder of TypeScript, shows them in one picture; `--lang` keeps it
to one. `--metrics` runs the repo's
own tests with coverage first, which lights the lamps; later runs reuse that report. `--mutate`
runs the repo's mutation tool first and lights a second, square lamp on every box: of the small
changes the tool made to the code, how many the tests caught. That works for Go, with
[gremlins](https://github.com/go-gremlins/gremlins), for Python, with
[mutmut](https://github.com/boxed/mutmut), for TypeScript and JavaScript, with
[Stryker](https://stryker-mutator.io), and for Rust, with [cargo-mutants](https://mutants.rs);
you install the tool yourself, and a run can take a long while. The same data
is written to `.umlv/data.json` for scripts and agents. `.umlv/policy.toml` is written once and is
yours to edit: which libraries show as ovals, which folders to leave out, the levels of the
dependency rule, proposals (other ways to group the folders, each drawn as a diagram of its own),
what to scan, your editor, and a custom coverage command.

`umlv --serve` keeps the page up to date while you work: it serves it at `http://127.0.0.1:8658/`
(this machine only; `--port` picks another port), scans again whenever a file changes, and the open
page redraws in place, keeping your folder, selection and zoom. With `--metrics` the tests run once,
at the start; after that the lamps follow the coverage report, which `umlv --metrics` in another
terminal writes again. `--mutate` works the same way. Ctrl-C stops it.

To keep `.umlv/` out of every repo's `git status`:

    printf '.umlv/\n' >> ~/.config/git/ignore

## Install

    go install ./cmd/umlv

Scanning needs the repo's own toolchain: `go`, `node`, `python3` or `cargo`. Coverage needs its test
tools: nothing extra for Go, `pytest-cov` for Python, `@vitest/coverage-v8` for vitest, nothing extra
for JavaScript tests written for Node's own runner (Node 20.11 or later), `cargo-llvm-cov` for Rust.

## Develop

    go vet ./... && go test ./... && node --test web/*.test.js
    go run ./cmd/umlv --metrics --no-open .     # the self-check: no amber or red

Design: [docs/design/architecture.md](docs/design/architecture.md).
Plan: [docs/impl/v1-plan.md](docs/impl/v1-plan.md).

The ideas come from unclebob's [uml-viewer](https://github.com/unclebob/uml-viewer); this is a
from-scratch rewrite in Go.
