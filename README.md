# crapgate

A CI gate for Go that fails when a function is both complex and poorly tested.

It scores every function, method and closure in non-test, non-generated files with the CRAP formula from Savoia and Evans (2007):

```
CRAP = complexity^2 x (1 - coverage)^3 + complexity
```

Complexity follows gocyclo's rules, except that each closure is scored on its own rather than counted toward the function around it. Coverage is the statement coverage from `go test -coverprofile`. A function fails when its score is above 30, the threshold the authors proposed. At 30, a function of complexity 5 passes untested, complexity 10 needs about 42% coverage, and anything above 30 fails however well it is tested.

## Install

crapgate needs Go 1.26 or newer.

```sh
go install github.com/astev89/crapgate@latest
```

The binary lands in `$(go env GOBIN)`, or `$(go env GOPATH)/bin` when that is empty, which must be on `PATH`. While this repository is private, also set `GOPRIVATE=github.com/astev89/*` and make sure git can authenticate to GitHub.

## Usage

Run it from the module root after the tests, in the same job:

```sh
go test -coverprofile=coverage.out ./...
crapgate
```

It reads `coverage.out` by default and checks `./...`. Pass packages as arguments to narrow it, and pass `-tags` if the tests ran with build tags.

Flags:

| Flag | Meaning |
|---|---|
| `-coverprofile` | coverage profile to read (default `coverage.out`) |
| `-threshold` | fail above this score (default 30) |
| `-baseline` | JSON file of functions allowed at or below their recorded score |
| `-write-baseline` | record every function above the threshold in `-baseline`, then exit 0 (except `init` and `func _`, which cannot be baselined) |
| `-changed-since` | only check functions whose lines changed since the merge base with this git ref |
| `-branches` | gobco `-stats` file or directory (repeatable); uses the lower of statement and branch coverage |
| `-tags` | build tags the tests ran with, comma separated |
| `-json` | also write every scored function to this JSON file |

### Existing code: baseline and changed-since

On an existing codebase, record today's failures once and commit the file:

```sh
crapgate -write-baseline -baseline crap-baseline.json
```

It overwrites the file with what the current run selects, so write it from a full run, not with `-changed-since` or a narrower package list.

After that, `crapgate -baseline crap-baseline.json` lets each recorded function stay at or below its recorded score (within 0.05), and fails new functions above 30 and recorded functions that get worse. If the baseline file does not exist, nothing is exempt. Baseline keys are the import path plus the function name, so moving a function between files of the same package keeps its entry. `init` and `func _`, and their closures, have no unique name and cannot be baselined.

On pull requests, also check only the functions the branch touched:

```sh
crapgate -changed-since origin/main
```

A function counts as changed when any of its lines changed between the merge base and HEAD. A file moved to another package, renamed between test and non-test, or with a changed `//go:build` or `// +build` line counts as wholly changed. The freshness checks still cover every file in scope, so stale coverage anywhere exits 2. Without `-baseline`, every touched function must meet the threshold, including legacy ones; add `-baseline crap-baseline.json` to keep recorded functions exempt. The checkout needs full history (`fetch-depth: 0` on GitHub Actions).

### Branch coverage with gobco (optional)

Go's toolchain only measures statements, which is lenient on branchy code. [gobco](https://github.com/rillig/gobco) measures whether each condition was both true and false. `scripts/branch-coverage.sh` runs it for every package; copy it into your repository and run it from the module root:

```sh
go install github.com/rillig/gobco@latest
go test -coverprofile=coverage.out ./...
scripts/branch-coverage.sh branch-coverage
crapgate -branches branch-coverage
```

Coverage then becomes the lower of statement and branch coverage. The script deletes its output directory before each run, so give it a directory used for nothing else. gobco runs the tests again and is several times slower than `go test`. It only instruments the default build, so the script refuses tags set through `GOFLAGS`; skip branch mode for builds that need tags.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | every checked function passes, `-write-baseline` wrote the file, or `-h` ran |
| 1 | at least one function fails |
| 2 | the measurement is missing, incomplete or stale, or the flags or files given are invalid, so nothing was judged |

Exit 2 covers, among other things: no profile, a source file newer than the profile, a file with code missing from the profile (often because its package's tests failed), a profile from different build tags, a function with conditions but no branch data in `-branches` mode, and uncommitted edits to a changed file in `-changed-since` mode.

## CI

GitHub Actions, gating every push against the baseline and pull requests on changed code. The Go that `setup-go` installs must be 1.26 or newer to build crapgate. While this repository is private, the default `GITHUB_TOKEN` of another repository cannot read it, so the install step also needs `GOPRIVATE` and a token with read access to crapgate.

```yaml
- uses: actions/checkout@v7
  with:
    fetch-depth: 0
- uses: actions/setup-go@v7
  with:
    go-version-file: go.mod
- run: go install github.com/astev89/crapgate@latest
- run: go test -coverprofile=coverage.out ./...
- run: crapgate -baseline crap-baseline.json
- if: github.event_name == 'pull_request'
  run: crapgate -changed-since origin/${{ github.base_ref }}
```

## Demo

`scripts/crap-demo.sh` walks the ratchet on the sample project in `testdata/sample`: a baseline for legacy code, an untested new function that fails, the same function passing once tested, and a baselined function failing when it gets worse. It also runs [go-crap](https://github.com/padiazg/go-crap) on the same states for comparison, so it needs `crapgate` and `go-crap` on `PATH`:

```sh
go install github.com/padiazg/go-crap@v0.5.1
bash scripts/crap-demo.sh "$PWD/testdata"
```

The script needs an absolute path. It builds a throwaway git repository in `testdata/crap-demo`, which is ignored.

## Limits

- Coverage measures what ran, not what was checked. A test without assertions still lowers the score.
- A Go profile has no source hash, so staleness is judged by file modification time.
- A different function with the same name in the same package inherits the old one's baseline entry, up to the recorded score.
