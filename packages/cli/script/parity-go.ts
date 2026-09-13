#!/usr/bin/env bun

// Parity harness: `go run ./cmd/lildax-go names --json` must print the same
// candidates[] as the Node launcher logic. Exits non-zero with a diff on
// mismatch.
//
// The Node side below is DUPLICATED from packages/cli/bin/lildax.cjs (the
// supportsAvx2 + musl probe + names IIFE) and mirrors
// go/launcher/launcher.CandidateNames. It is duplicated on purpose: lildax.cjs
// must stay byte-identical by default, so this harness owns its copy and fails
// loudly on drift instead of refactoring the launcher.

import { $ } from "bun"
import childProcess from "child_process"
import fs from "fs"
import os from "os"
import path from "path"

const platformMap: Record<string, string> = { darwin: "darwin", linux: "linux", win32: "windows" }
const platform = platformMap[os.platform()] || os.platform()
const archMap: Record<string, string> = { x64: "x64", arm64: "arm64", arm: "arm" }
const arch = archMap[os.arch()] || os.arch()
const base = "@opencode-ai/cli-" + platform + "-" + arch

function supportsAvx2() {
  if (arch !== "x64") return false
  if (platform === "linux") {
    try {
      return /(^|\s)avx2(\s|$)/i.test(fs.readFileSync("/proc/cpuinfo", "utf8"))
    } catch {
      return false
    }
  }
  if (platform === "darwin") {
    try {
      const result = childProcess.spawnSync("sysctl", ["-n", "hw.optional.avx2_0"], { encoding: "utf8", timeout: 1500 })
      return result.status === 0 && (result.stdout || "").trim() === "1"
    } catch {
      return false
    }
  }
  if (platform === "windows") {
    const command =
      '(Add-Type -MemberDefinition "[DllImport(""kernel32.dll"")] public static extern bool IsProcessorFeaturePresent(int ProcessorFeature);" -Name Kernel32 -Namespace Win32 -PassThru)::IsProcessorFeaturePresent(40)'
    for (const executable of ["powershell.exe", "pwsh.exe", "pwsh", "powershell"]) {
      try {
        const result = childProcess.spawnSync(executable, ["-NoProfile", "-NonInteractive", "-Command", command], {
          encoding: "utf8",
          timeout: 3000,
          windowsHide: true,
        })
        if (result.status !== 0) continue
        const output = (result.stdout || "").trim().toLowerCase()
        if (output === "true" || output === "1") return true
        if (output === "false" || output === "0") return false
      } catch {
        continue
      }
    }
  }
  return false
}

const baseline = arch === "x64" && !supportsAvx2()
const musl = (() => {
  if (platform !== "linux") return false
  try {
    if (fs.existsSync("/etc/alpine-release")) return true
    const result = childProcess.spawnSync("ldd", ["--version"], { encoding: "utf8" })
    return ((result.stdout || "") + (result.stderr || "")).toLowerCase().includes("musl")
  } catch {
    return false
  }
})()

const expected =
  platform === "linux"
    ? musl
      ? arch === "x64"
        ? baseline
          ? [`${base}-baseline-musl`, `${base}-musl`, `${base}-baseline`, base]
          : [`${base}-musl`, `${base}-baseline-musl`, base, `${base}-baseline`]
        : [`${base}-musl`, base]
      : arch === "x64"
        ? baseline
          ? [`${base}-baseline`, base, `${base}-baseline-musl`, `${base}-musl`]
          : [base, `${base}-baseline`, `${base}-musl`, `${base}-baseline-musl`]
        : [base, `${base}-musl`]
    : arch === "x64"
      ? baseline
        ? [`${base}-baseline`, base]
        : [base, `${base}-baseline`]
      : [base]

const cliRoot = path.resolve(import.meta.dirname, "..")
const launcherDir = path.resolve(cliRoot, "..", "..", "go", "launcher")
process.chdir(launcherDir)
const raw = await $`go run ./cmd/lildax-go names --json`.text()
const got = JSON.parse(raw) as {
  platform: string
  arch: string
  baseline: boolean
  musl: boolean
  candidates: string[]
}

const diffs: string[] = []
const check = (name: string, a: unknown, b: unknown) => {
  if (JSON.stringify(a) !== JSON.stringify(b)) diffs.push(`${name}: go=${JSON.stringify(a)} node=${JSON.stringify(b)}`)
}
check("platform", got.platform, platform)
check("arch", got.arch, arch)
check("baseline", got.baseline, baseline)
check("musl", got.musl, musl)
check("candidates", got.candidates, expected)

if (diffs.length > 0) {
  console.error("parity mismatch (go vs node):")
  for (const line of diffs) console.error("  " + line)
  process.exit(1)
}
console.log(`parity ok: platform=${got.platform} arch=${got.arch} baseline=${got.baseline} musl=${got.musl}`)
console.log(`candidates: ${got.candidates.join(" ")}`)
