#!/usr/bin/env bun

// Go launcher build. Default is host-only (no matrix) and does NOT alter
// script/build.ts or its 12-target Bun matrix: it compiles ./cmd/lildax-go
// for the HOST only and prints the artifact path. With --matrix it
// cross-compiles all 6 OS/arch combos (stdlib-only, no CGO) and prints a
// table, skipping failures with a reason instead of aborting.
// To try a binary locally, copy it next to bin/lildax.cjs as lildax-go(.exe)
// or point OPENCODE_GO_BIN at it, then run with OPENCODE_LAUNCHER=go.
//
// Musl vs glibc and baseline vs AVX2 need NO separate Go binary (see
// go/launcher/WIRING.md GOOS/GOARCH mapping table): one Go binary per
// OS/arch covers every Bun row, so the matrix is 3 OS x 2 arch = 6.

import { $ } from "bun"
import path from "path"

const cliRoot = path.resolve(import.meta.dirname, "..")
const launcherDir = path.resolve(cliRoot, "..", "..", "go", "launcher")

if (!process.argv.includes("--matrix")) {
  const ext = process.platform === "win32" ? ".exe" : ""
  const out = path.join(cliRoot, "dist", `lildax-go-${process.platform}-${process.arch}${ext}`)

  process.chdir(launcherDir)
  await $`go build -o ${out} ./cmd/lildax-go`
  console.log(out)
  process.exit(0)
}

// Matrix: GOOS/GOARCH -> Node-style <platform>-<arch> to match the host
// artifact naming (process.platform/process.arch) and the npm per-row
// packages (@opencode-ai/cli-<platform>-<arch>). win32 is Node's name for
// Go's windows; x64 is Node's name for Go's amd64.
const matrix: { goos: string; goarch: string; platform: string; arch: string; ext: string }[] = [
  { goos: "linux", goarch: "amd64", platform: "linux", arch: "x64", ext: "" },
  { goos: "linux", goarch: "arm64", platform: "linux", arch: "arm64", ext: "" },
  { goos: "darwin", goarch: "amd64", platform: "darwin", arch: "x64", ext: "" },
  { goos: "darwin", goarch: "arm64", platform: "darwin", arch: "arm64", ext: "" },
  { goos: "windows", goarch: "amd64", platform: "win32", arch: "x64", ext: ".exe" },
  { goos: "windows", goarch: "arm64", platform: "win32", arch: "arm64", ext: ".exe" },
]

console.log("GOOS\tGOARCH\tartifact\tresult")
let failures = 0
for (const item of matrix) {
  const out = path.join(cliRoot, "dist", `lildax-go-${item.platform}-${item.arch}${item.ext}`)
  const proc = Bun.spawn(["go", "build", "-o", out, "./cmd/lildax-go"], {
    cwd: launcherDir,
    env: { ...process.env, GOOS: item.goos, GOARCH: item.goarch, CGO_ENABLED: "0" },
    stdout: "pipe",
    stderr: "pipe",
  })
  const exit = await proc.exited
  if (exit === 0) {
    console.log(`${item.goos}\t${item.goarch}\t${out}\tok`)
  } else {
    failures++
    const errText = (await new Response(proc.stderr).text()).trim().split("\n").at(0) ?? `exit ${exit}`
    console.log(`${item.goos}\t${item.goarch}\t${out}\tSKIP (${errText || `exit ${exit}`})`)
  }
}
// Musl/baseline share the same binary: no -musl / -baseline flavors emitted.
console.log(`matrix done: ${matrix.length - failures}/${matrix.length} ok (musl/baseline reuse the same binary, no extra rows)`)
if (failures === matrix.length) process.exit(1)
