# Go launcher (strangler Phase 1)

Upstream: `github.com/ncdevshiv/nc-opencode` (`dev-hybrid`), module `github.com/ncdevshiv/nc-opencode/go/launcher`.

Go-first strangler boundary for the `lildax` launcher. TypeScript remains
authoritative for product behavior; this module ports launcher-side
mechanics with stdlib only (no CGO, no external deps).

## Boundary

| Area | TS source of truth | Go port | Notes |
| --- | --- | --- | --- |
| Daemon registration | `packages/cli/src/services/daemon.ts` | `daemon/` | `Registration{id,version,url,pid}`, `server.json` + `password` 0600 atomic tmp+rename, `healthy` via `GET {url}/api/health` 2s timeout, version check, `SIGTERM→50ms×100→SIGKILL`, `serve --register` detached spawn, PID-reuse safety, heartbeat + finalizer helpers |
| Launcher | `packages/cli/bin/lildax.cjs` | `launcher/` | `OPENCODE_BIN_PATH`, platform/arch/musl/baseline matrix, `supportsAvx2` (1.5s darwin sysctl / 3s windows PS per-exe / 3s ldd timeouts, timeout counts as false), stdio inherit + signal forwarding (3 POSIX: `SIGINT/SIGTERM/SIGHUP`; 2 Windows: `Interrupt/SIGTERM`) |
| Shell lookup | `packages/core/src/util/which.ts`, `packages/core/src/shell.ts` | `shellx/` | `META` table, `full`/`meta`/`resolve`, `which` with `PATHEXT`, `killTree` (`taskkill` vs `kill(-pid)` + 200ms `SIGKILL` fallback) |
| PTY codec | `packages/core/src/pty/protocol.ts` | `ptycodec/` | `REPLAY_CHUNK` 64k, `metaFrame` `0x00`+JSON, `chunks`, `decodeInput` drops invalid UTF-8 |
| Clipboard | `packages/tui/src/clipboard.ts` | `clipboard/` | `copyCommand` selection (darwin/linux/win32), OSC52 passthrough |

## Non-goals (still TS)

- `Protocol openapi.json` stays the IDL; no OpenAPI drift in this phase.
- TS server behavior is unchanged; the Go daemon only speaks the existing
  `GET /api/health` (`v2.health.get`) contract with `Basic` auth from the
  password file, exactly like `ServerAuth.headers()`.
- No business logic, no new IPC, no config schema changes.

## Byte-identical intent and known deltas

- JSON field names and temp-file naming (`server.json.<id>.tmp`,
  `password.tmp`) match TS.
- Poll intervals match TS: 50ms×100 for start/stop, 10s heartbeat, 2s
  health timeout, 200ms `SIGKILL` fallback in `killTree`.
- `ptycodec.Chunks` splits Go strings by bytes; TS slices JS strings by
  UTF-16 units. ASCII frames are identical; multibyte boundaries may differ
  while preserving byte order.
- `0600` file modes are best-effort on Windows (Go honors them on POSIX).
- Windows process-existence probes use `OpenProcess` + `GetExitCodeProcess`
  (`STILL_ACTIVE==259` means running; a terminated-but-openable PID counts
  as stopped); POSIX uses `kill(pid,0)`.
- Windows signal semantics: Go cannot deliver `SIGTERM` on Windows, so
  `signalPID` calls `Process.Kill` (`TerminateProcess`, immediate terminate)
  for both `SIGTERM` and `SIGKILL`. Daemon `StopProcess` still converges via
  the 50ms×100 (≈5s) poll + `SIGKILL` escalation no-op; launcher forwarding
  covers 2 signals on Windows vs 3 on POSIX (`SIGHUP` has no Windows
  equivalent).
- Detached spawn uses `Setsid` on POSIX and
  `DETACHED_PROCESS|NEW_PROCESS_GROUP|HideWindow` (no console popup) on Windows.
- `shellx.Which` searches `PATH`+`extraBin` only (callers pass
  `Global.Path.bin` as `extraBin`); rooted paths are owned by `Resolve`.
  `shellx.KillTree` matches TS exactly: group `SIGTERM`/`SIGKILL` on `-pid`,
  single-PID `SIGTERM`/`SIGKILL` fallback when group signaling fails (the
  fallback never signals `-pid`, avoiding PID-reuse blast radius).
- `ptycodec.Chunks("")` returns an empty non-nil slice matching TS `[]`
  (JSON-marshals as `[]`, not `null`).
- `ptycodec.DecodeInput` covers the `string` + binary branches. Go has no
  `ArrayBuffer` type: JS `Uint8Array` and `ArrayBuffer` payloads both arrive
  as `[]byte`, so only `string` + `[]byte` exist here.
- `FindBinary`/`GitBash` are intentionally stricter than TS `fs.existsSync`
  (which is true for directories too): Go requires `!IsDir()` (`GitBash`
  additionally requires `size > 0`, matching TS `stat(file)?.size` truthiness)
  so a directory can never be selected as an executable.
- `daemon.Register` writes the registration and returns the owner id; the
  10s heartbeat loop and scope finalizer from `daemon.ts` `register()` are
  caller-owned via `ShouldSelfTerminate`/`UnregisterIfOwned` (accepted
  deferral — no background goroutine is started inside `Register`).
- Healthy-failure prefixes are byte-identical to `daemon.ts`
  (`Registered server is not healthy`, `Registered server version does not
  match the client`, `Failed to resolve CLI entrypoint`,
  `Failed to start server`); the status-code and decode variants append
  `: status %d` / `: %w` context after the identical prefix.
- `clipboard.CopyCommand` accepts both `"windows"` (`runtime.GOOS`) and
  `"win32"` (Node `os.platform()`) for the same powershell path.

## Verify

```sh
go vet ./...
go test ./...
```
