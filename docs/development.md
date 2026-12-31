# Development and contributing

[Architecture & UI](architecture.md) · [Security](security.md) · [Distribution & CI](distribution.md) · [Roadmap](roadmap.md)

Keep contributions focused, reviewable, and grounded in the current codebase. Read `README.md`, `README-zh.md`, and the relevant guide in `docs/` before changing architecture or behavior.

## Local setup

Prerequisites: **Go 1.26.1+**, **Node 24.15+**, **npm 11+**, **Make**, and **Python 3** (plus Docker for image checks).

```sh
npm --prefix web ci
go mod download
MEDIAGRAP_LISTEN=127.0.0.1:8080 npm run dev
```

For Orca worktrees, the repository `orca.yaml` shares the primary checkout's ignored `web/node_modules` directory into each new local worktree. Run `npm --prefix web ci` once in the primary checkout to seed it.

`npm run dev` runs `make dev`, starting both the Go API (`127.0.0.1:8080`) and Vite dev server. Open the URL Vite prints—it proxies `/api`, `/healthz`, `/readyz`, and `/source` to Go.

To point local dev at synthetic media directories, create an ignored `.env.local`:

```dotenv
MEDIAGRAP_MEDIA_ROOTS=/absolute/path/to/synthetic/movies,/absolute/path/to/synthetic/shows
```

Local state lives in `.local/config` and `.local/cache` (Git-ignored). For first-run setup, enter the one-time credential from `.local/config/setup-token` in the administrator form. Always test with temporary synthetic media, never real personal libraries or live credentials.

To build a single local development binary (with embedded web UI):

```sh
make build
MEDIAGRAP_CONFIG_DIR=./.local/config MEDIAGRAP_CACHE_DIR=./.local/cache \
  MEDIAGRAP_LISTEN=127.0.0.1:8080 ./bin/mediagrap
```

Note: `make build` is a development binary (`/source` returns 503). For release/distribution builds, see [Distribution](distribution.md#native-builds-and-rebuild-limits).

## Checks

Run all required checks sequentially and fail-fast from the repository root:

```sh
make check
```

CI runs this exact command (`Go and web checks`) with Node 24.15.0 and the Go version from `go.mod`. It verifies tool versions first and never installs dependencies or reformats files automatically.

Equivalent individual commands:

```sh
set -e
files=$(gofmt -l cmd internal)
if [ -n "$files" ]; then printf '%s\n' "$files"; exit 1; fi
go vet ./...
go test -race -timeout 20m ./...
python3 -m unittest discover -s scripts -p 'test_*.py'
npm --prefix web run typecheck
npm --prefix web run test
npm --prefix web run build
git diff --check
```

- There is **no standalone frontend lint script**—typecheck, Vitest, and the production build are the frontend gates.
- If a local Node version's experimental Web Storage conflicts with jsdom, run `NODE_OPTIONS=--no-experimental-webstorage npm --prefix web run test`.
- `make format` writes Go formatting changes; run it intentionally.

CI also checks both embedded movie and TV inspectors in headless Chromium after `make check`. To run it locally with the locked web dependencies installed, use the following commands from the repository root. On Linux CI, add `--with-deps` to the browser install command for system libraries.

```sh
web/node_modules/.bin/playwright install --only-shell chromium
make build
npm --prefix web run test:nfo
npm --prefix web run test:rename
npm --prefix web run test:password
```

Each test starts the development binary on loopback with an isolated SQLite database. The account case changes the administrator password, verifies a rejected current password, and signs in again with the new password. The movie case checks the on-disk XML, cancellation, an external edit and a file-only retry after returning to the catalog. The TV case covers two synthetic shows, shared season targets, switching shows during a save, changing episodes during a preview, and reopening saved details. The rename cases exercise folder contents, stale previews, subtitle suffixes, multi-episode files and stable media IDs after rescanning. Together the suites check actual file contents at 1366, 360 and 390 px. Run as a non-root user to exercise read-only permissions. On macOS, use `TMPDIR=/private/tmp` when the default temporary directory contains a symlink and the relocation test rejects it.

Useful targeted tests and synthetic benchmarks:

```sh
go test ./internal/library -run 'TestCatalogSingleConnection|TestScan|TestRenamePlanIncrementalClassification' -count=1
go test ./internal/library -run 'TestMovieCatalogUsesIndexedSidecarsWithoutDirectoryReads|TestMovieCatalogSearchIncludesRelativePath|TestTVShowDetailSharesOneSnapshotPerDirectory|TestTVShowListAndDetailIgnoreAiredDatesForMissingEpisodes' -count=1
go test ./internal/httpapi -run 'TestReadiness|TestLiveness|TestSource|TestSession' -count=1
go test ./internal/jobs -run TestConcurrentScanQueueAndRetry -count=1
go test ./internal/library -run '^$' -bench '^BenchmarkScanReaders(NFO)?$' -benchtime=1x -count=3
```

For UI changes, verify both desktop and mobile (~360–390px) layouts, keyboard navigation, English/Chinese labels, and draft/selection-generation guards.

## Proposing a change

1. Describe the problem, expected behavior, and data-safety impact clearly.
2. Keep changes small and coherent, using conventional commit messages (e.g. `fix(library): preserve media identity on directory rename`).
3. Add regression tests for the changed behavior (filesystem conflicts/symlinks, NFO round trips, migrations, provider mocks, job cancellation/recovery).
4. Update the matching guide in `docs/` (and READMEs when entry-point behavior changes).
5. Ensure no secrets, local state, or unrelated files are staged. Preserve third-party notices ([legal](legal/README.md)) and use the [security process](security.md#reporting-a-vulnerability) for vulnerabilities.

## Release boundary

PRs and pushes to `dev`/`main` run CI checks only. Official releases happen only via manually pushed, owner-approved tags (`vX.Y.Z-rc.N` on `dev` tip for previews; `vX.Y.Z` on `main` tip for stable). See [Manual short-tag release](distribution.md#manual-short-tag-release).
