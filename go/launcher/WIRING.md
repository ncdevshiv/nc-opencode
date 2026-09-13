# Go launcher wiring (opt-in, default unchanged)

Upstream: `github.com/ncdevshiv/nc-opencode` (`dev-hybrid`), module `github.com/ncdevshiv/nc-opencode/go/launcher`.

The Go launcher (`go/launcher`) is **dormant by default**. TypeScript remains
authoritative for product behavior; this document describes how the Go binary
plugs into distribution without changing the default path.

## Opt-in dispatch

`packages/cli/bin/lildax.cjs` checks `OPENCODE_LAUNCHER` at the top:

| `OPENCODE_LAUNCHER` | Behavior |
| --- | --- |
| unset (default) | Byte-identical Node logic: resolve + spawn exactly as before. |
| `go` | Exec the Go binary with the same argv, then fall back silently to the Node logic on any spawn error. |

Go binary lookup (in order):

1. `$OPENCODE_GO_BIN` when set.
2. Sibling `lildax-go(.exe)` next to `lildax.cjs` (same directory).

When spawning Go, `lildax.cjs` hands off its own directory via
`OPENCODE_CJS_DIR=dispatchDir` in the child env. Go platform-binary lookup
(`$OPENCODE_BIN_PATH`, cached `.lildax`, `findBinary` walk-up) uses as walk
root, in order:

1. `$OPENCODE_CJS_DIR` when set (cjs→Go dir hand-off).
2. The Go binary's own directory (`os.Executable` dir).

`$OPENCODE_CJS_DIR` is only for binary lookup, never for state-dir
resolution. When the Go binary is a sibling copy next to `lildax.cjs` both
sources agree, so behavior is unchanged; when `$OPENCODE_GO_BIN` points
elsewhere the walk-up/`.lildax` still resolves from the cjs dir like Node.

Fallback is **silent** (no stderr line) by design: the launcher sits on every
CLI invocation including piped/plumbed flows, so a missing opt-in binary must
never pollute output. A non-zero exit from a successfully spawned Go binary is
propagated, not treated as a fallback trigger — only spawn failure falls back.
Set `OPENCODE_LAUNCHER_DEBUG=1` (any non-empty value) to print a one-line
`lildax: Go launcher fallback (<bin>: <error>)` hint to stderr before
falling back; unset (default) keeps pipes clean.

| `OPENCODE_LAUNCHER_DEBUG` | Behavior |
| --- | --- |
| unset (default) | Silent fallback, no stderr output. |
| non-empty (e.g. `1`) | One-line fallback hint with dispatch bin + spawn error. |

Rollback: unset `OPENCODE_LAUNCHER` (and optionally delete the sibling binary).
No rebuild or config change is required.

## Host build hook + matrix

`packages/cli/script/build-go.ts` compiles the Go launcher. Default is host
only and prints the artifact path:

```sh
bun run script/build-go.ts   # from packages/cli
```

It runs `go build -o dist/lildax-go-<platform>-<arch>[.exe] ./cmd/lildax-go`
from `go/launcher` (`<platform>`/`<arch>` are Node-style:
`linux`/`darwin`/`win32` + `x64`/`arm64`, matching `process.platform` /
`process.arch`). It does not touch `packages/cli/script/build.ts` or its
12-target Bun matrix. To try the result locally:

```sh
cp packages/cli/dist/lildax-go-<platform>-<arch>[.exe] packages/cli/bin/lildax-go[.exe]
OPENCODE_LAUNCHER=go OPENCODE_GO_BIN=... lildax --version
```

With `--matrix` it cross-compiles all 6 OS/arch combos (stdlib-only,
`CGO_ENABLED=0`, so plain `GOOS`/`GOARCH` env is sufficient) and prints a
table, skipping failures with a reason instead of aborting:

```sh
bun run script/build-go.ts -- --matrix   # from packages/cli
```

Output is `dist/lildax-go-<platform>-<arch>[.exe]` per row (same Node-style
naming as host; `win32` = Go `windows`, `x64` = Go `amd64`):

| GOOS | GOARCH | artifact | covers Bun rows |
| --- | --- | --- | --- |
| linux | amd64 | `lildax-go-linux-x64` | `linux-x64`, `linux-x64-musl`, `linux-x64-baseline`, `linux-x64-baseline-musl` |
| linux | arm64 | `lildax-go-linux-arm64` | `linux-arm64`, `linux-arm64-musl` |
| darwin | amd64 | `lildax-go-darwin-x64` | `darwin-x64`, `darwin-x64-baseline` |
| darwin | arm64 | `lildax-go-darwin-arm64` | `darwin-arm64` |
| windows | amd64 | `lildax-go-win32-x64.exe` | `windows-x64`, `windows-x64-baseline` |
| windows | arm64 | `lildax-go-win32-arm64.exe` | `windows-arm64` |

ASSERT: musl vs glibc and baseline vs AVX2 need NO separate Go binary —
one Go binary per OS/arch covers every Bun row (musl is libc-only,
baseline is a runtime CPU check). The matrix therefore emits exactly 6
artifacts, never `-musl` / `-baseline` flavors.

## Parity harness

`packages/cli/script/parity-go.ts` runs
`go run ./cmd/lildax-go names --json` and compares
`{platform,arch,baseline,musl,candidates[]}` against the Node launcher logic
(duplicated from `lildax.cjs` on purpose so the launcher stays untouched).
Exit non-zero with a diff on mismatch:

```sh
bun run script/parity-go.ts  # from packages/cli
```

## Subcommands

- `lildax-go run [args...]` (default when no subcommand): `launcher.ResolveTarget`
  + `launcher.Run`, mirroring `lildax.cjs` (`$OPENCODE_BIN_PATH`, cached
  `.lildax`, `findBinary` walk-up from `$OPENCODE_CJS_DIR` else exe dir,
  stdio inherit + signal forwarding). Bare `-h`/`--help` forward here as
  passthrough to the platform binary, exactly like TS (only the `help`
  spelling shows launcher help).
- `lildax-go help`: print launcher usage to stderr, exit 0.
- `lildax-go names --json`: parity output for the harness above.
- `lildax-go daemon status [--state-dir DIR] [--version V]`: read-only status —
  `daemon.Status` then print the URL or exit 1. No spawn, no kill.
- `lildax-go daemon start [--state-dir DIR] [--version V] [--serve-bin PATH] [--serve-arg ARG]... [-- extra...]`:
  mirror `daemon.ts` start — reuse a compatible live server
  (`healthy` + version match + `IsCompiled(serveBin)`), else stop the stale
   one via `StopProcess` (PID-reuse safe), spawn
   `<serveBin> serve --register [extra...]` detached (`Setsid` on POSIX,
   `DETACHED_PROCESS|NEW_PROCESS_GROUP|HideWindow` (no console popup) on Windows, stdio ignored), then poll
  `Compatible` 50ms×100 and print the URL. Serve binary resolution:
  `--serve-bin` > `$OPENCODE_SERVE_BIN` > `launcher.ResolveTarget(walkRoot)`
  (same `$OPENCODE_BIN_PATH` / `.lildax` / walk-up lookup as `run`). A `bun`
  serveBin fails fast with `Failed to resolve CLI entrypoint` (TS parity:
  uncompiled needs an entrypoint; the Go path has none). Extra args are
  repeatable `--serve-arg` plus trailing `-- extra...`.
- `lildax-go daemon stop [--state-dir DIR] [--version V]`: mirror `daemon.ts`
  stop — `healthy` + `SameRegistration` guard, `SIGTERM` → poll 50ms×100 →
  `SIGKILL`, then remove `server.json`. `--version` is accepted for symmetry
  but unused (TS stops any healthy server regardless of version). Missing or
  stale registrations just remove the file, exit 0.
- `lildax-go daemon heartbeat --id ID [--state-dir DIR] [--interval DURATION] [--once]`:
  caller-owned loop via `daemon.ShouldSelfTerminate` (no goroutine in lib) —
  block on `--interval` (default 10s = `HeartbeatInterval`, `time.ParseDuration`
  syntax) and exit non-zero when the file is missing or holds another id,
  mirroring TS `register()` heartbeat `SIGTERM self`. `--once` does a single
  check (owned → 0, takeover/missing → 1) for tests.

State-dir resolution mirrors `packages/core/src/global.ts` + `xdg-basedir`
(which has **no** darwin special case — the fallback is always
`<home>/.local/state/opencode`, not `~/Library/Application Support`):

`--state-dir` > `$OPENCODE_STATE_DIR` > `$XDG_STATE_HOME/opencode` >
`<home>/.local/state/opencode`, where `<home>` is `$OPENCODE_TEST_HOME` when
set, else the OS home. Version defaults to `--version` > `$OPENCODE_VERSION` >
`"local"` (mirrors `InstallationVersion`).

Note: `daemon.Status` removes a stale `server.json` on dead registrations,
exactly like TS `status()` — so "read-only" means no spawn/kill, with the same
stale-file cleanup parity as TypeScript.

## GOOS/GOARCH mapping for the 12 Bun targets

The Bun matrix (`packages/cli/script/build.ts`) varies OS/arch/ABI/CPU, but
Go only varies `GOOS`/`GOARCH`: musl vs glibc needs no separate Go binary
(stdlib-only, no CGO) and baseline vs AVX2 is a runtime CPU check, not a
build flavor. One Go binary per OS/arch covers every row.

| Bun target (os/arch/abi/avx2) | Package `@opencode-ai/cli-…` | GOOS | GOARCH |
| --- | --- | --- | --- |
| linux / arm64 | `linux-arm64`, `linux-arm64-musl` | linux | arm64 |
| linux / x64 | `linux-x64`, `linux-x64-musl` | linux | amd64 |
| linux / x64 baseline | `linux-x64-baseline`, `linux-x64-baseline-musl` | linux | amd64 |
| darwin / arm64 | `darwin-arm64` | darwin | arm64 |
| darwin / x64 | `darwin-x64` | darwin | x64 |
| darwin / x64 baseline | `darwin-x64-baseline` | darwin | x64 |
| win32 / arm64 | `windows-arm64` | windows | arm64 |
| win32 / x64 | `windows-x64` | windows | amd64 |
| win32 / x64 baseline | `windows-x64-baseline` | windows | amd64 |

(Note: `win32` in Bun/Node target names maps to Go `windows` and package
suffix `windows`, matching `lildax.cjs` platform mapping.)

## What is NOT wired yet (true non-goals)

- No npm publish step for `lildax-go` (matrix artifacts are built locally;
  publishing per-row packages / registry wiring is a separate release task).
- No `.lildax` cache writes from Go (Go only reads the cache like `run`).
- Heartbeat ownership + scope finalizer stay caller-owned via
  `ShouldSelfTerminate` / `UnregisterIfOwned` by design (no background
  goroutine inside the library) — the `daemon heartbeat` subcommand is the
  tested equivalent loop living in `cmd`.

All prior deferrals are now wired: `daemon start` / `stop` /
`heartbeat --once` + loop, matrix distribution (`build-go.ts --matrix`),
and `serve` spawning from the Go path (`StartWithServeBin` detached +
`--serve-bin` / `$OPENCODE_SERVE_BIN` / `ResolveTarget`).

## CUTOVER (opt-in → default checklist)

Branch: `dev-hybrid` (`github.com/ncdevshiv/nc-opencode`).

Dormant-by-default today: unset `OPENCODE_LAUNCHER` keeps byte-identical
Node behavior. To cut over a host or release row:

1. Build: `bun run script/build-go.ts -- --matrix` (from `packages/cli`);
   confirm `matrix done: 6/6 ok` (or note per-row `SKIP (<reason>)`).
2. Publish per-row OR copy sibling: either attach each
   `dist/lildax-go-<platform>-<arch>[.exe]` to its npm row
   (`@opencode-ai/cli-<platform>-<arch>`, musl/baseline rows reuse the same
   file — see matrix table) or `cp` the matching artifact next to
   `bin/lildax.cjs` as `lildax-go[.exe]` for a local try.
3. Flip opt-in: `OPENCODE_LAUNCHER=go` (optionally `OPENCODE_GO_BIN=<path>`
   to pin, else sibling lookup). Verify:
   - `bun run script/parity-go.ts` → `parity ok`
   - `lildax-go daemon status --state-dir <tmp> --version <v>` → exit 1
     on empty, URL on live (stale file is removed, TS parity)
   - `lildax-go daemon start --state-dir <tmp> --version <v> --serve-bin <bin>`
     → prints URL (reuse on second call)
   - `lildax-go daemon stop --state-dir <tmp>` → exit 0, file removed
   - `lildax-go daemon heartbeat --state-dir <tmp> --id <id> --once`
     → 0 owned, 1 on foreign/missing
4. Monitor: `daemon status` in the healthcheck (exit 1 = no compatible
   server; stale cleanup is automatic). `OPENCODE_LAUNCHER_DEBUG=1` surfaces
   the one-line Go fallback hint if the spawn ever fails.
5. Rollback: unset `OPENCODE_LAUNCHER` (and optionally delete the sibling
   binary). No rebuild or config change required.

What flips the default (NOT done): a one-line change at the top of
`packages/cli/bin/lildax.cjs` from `process.env.OPENCODE_LAUNCHER === "go"`
to default-Go (e.g. `!== "node"`). Nothing flips until that line changes.

What monitors: `daemon status` exit code + URL in the healthcheck; the
`heartbeat` loop exiting non-zero means another owner took over.
