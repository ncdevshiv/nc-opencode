// Command lildax-go is the opt-in Go launcher for lildax.
//
// It is dormant by default: packages/cli/bin/lildax.cjs only execs this
// binary when OPENCODE_LAUNCHER=go, otherwise Node behavior is byte-identical.
//
// Subcommands:
//
//	lildax-go run [--] [args...]   resolve + exec the platform binary (default
//	                               when no subcommand is given)
//	lildax-go names --json         print {platform,arch,baseline,musl,
//	                               candidates[]} for parity with lildax.cjs
//	lildax-go daemon status        read-only status: print the registered URL
//	                               or exit 1 when no compatible server exists
//	lildax-go daemon start         mirror daemon.ts start: reuse compatible,
//	                               else spawn <serveBin> serve --register
//	                               detached and poll 50msx100, print url
//	lildax-go daemon stop          mirror daemon.ts stop: SIGTERM->poll->
//	                               SIGKILL with PID-reuse safety, remove file
//	lildax-go daemon heartbeat     caller-owned 10s loop via
//	                               ShouldSelfTerminate; exit non-zero when
//	                               another owner took over (--once for tests)
//	lildax-go help                 print launcher usage (only this spelling;
//	                               bare -h/--help forward to the platform
//	                               binary like lildax.cjs passthrough)
//
// Daemon start/stop/heartbeat are wired here via daemon.StartWithServeBin,
// daemon.Stop, and daemon.ShouldSelfTerminate. The 10s heartbeat loop lives
// in this cmd (no goroutine inside the library); PID-reuse safety is
// preserved by daemon.StopProcess re-reading healthy() before each signal.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ncdevshiv/nc-opencode/go/launcher/daemon"
	"github.com/ncdevshiv/nc-opencode/go/launcher/launcher"
)

// namesOutput is the JSON shape printed by `names --json`.
type namesOutput struct {
	Platform   string   `json:"platform"`
	Arch       string   `json:"arch"`
	Baseline   bool     `json:"baseline"`
	Musl       bool     `json:"musl"`
	Candidates []string `json:"candidates"`
}

func buildNamesOutput() namesOutput {
	return namesOutput{
		Platform:   launcher.Platform(),
		Arch:       launcher.Arch(),
		Baseline:   launcher.IsBaseline(),
		Musl:       launcher.IsMusl(),
		Candidates: launcher.Names(),
	}
}

func runNames(args []string) int {
	asJSON := false
	for _, a := range args {
		if a == "--json" {
			asJSON = true
			continue
		}
		fmt.Fprintf(os.Stderr, "usage: lildax-go names [--json]\n")
		return 2
	}
	out := buildNamesOutput()
	if !asJSON {
		for _, c := range out.Candidates {
			fmt.Println(c)
		}
		return 0
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	return 0
}

// resolveStateDir mirrors Global.Path.state in packages/core/src/global.ts:
// xdg-basedir has no darwin special case, so the fallback is always
// <home>/.local/state/opencode where <home> is OPENCODE_TEST_HOME when set.
// Precedence: --state-dir flag > OPENCODE_STATE_DIR > XDG_STATE_HOME/opencode
// > <home>/.local/state/opencode.
func resolveStateDir(override string) string {
	if override != "" {
		return override
	}
	if v := os.Getenv("OPENCODE_STATE_DIR"); v != "" {
		return v
	}
	if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return filepath.Join(v, "opencode")
	}
	home := os.Getenv("OPENCODE_TEST_HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	return filepath.Join(home, ".local", "state", "opencode")
}

// resolveVersion mirrors InstallationVersion: the compiled OPENCODE_VERSION
// when provided via --version/OPENCODE_VERSION, else "local".
func resolveVersion(override string) string {
	if override != "" {
		return override
	}
	if v := os.Getenv("OPENCODE_VERSION"); v != "" {
		return v
	}
	return "local"
}

// resolveServeBin mirrors the serve spawn target: --serve-bin flag, else
// OPENCODE_SERVE_BIN, else launcher.ResolveTarget(walkRoot) (the same
// $OPENCODE_BIN_PATH / .lildax / walk-up lookup used for `run`).
func resolveServeBin(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if v := os.Getenv("OPENCODE_SERVE_BIN"); v != "" {
		return v, nil
	}
	target, _, err := launcher.ResolveTarget(walkRoot())
	if err != nil {
		return "", err
	}
	return target, nil
}

func runDaemonStatus(args []string) int {
	stateDir := ""
	version := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--state-dir" && i+1 < len(args):
			i++
			stateDir = args[i]
		case strings.HasPrefix(a, "--state-dir="):
			stateDir = strings.TrimPrefix(a, "--state-dir=")
		case a == "--version" && i+1 < len(args):
			i++
			version = args[i]
		case strings.HasPrefix(a, "--version="):
			version = strings.TrimPrefix(a, "--version=")
		default:
			fmt.Fprintf(os.Stderr, "usage: lildax-go daemon status [--state-dir DIR] [--version V]\n")
			return 2
		}
	}
	dir := resolveStateDir(stateDir)
	url, ok := daemon.Status(dir, resolveVersion(version))
	if !ok {
		return 1
	}
	fmt.Println(url)
	return 0
}

const daemonStartUsage = "usage: lildax-go daemon start [--state-dir DIR] [--version V] [--serve-bin PATH] [--serve-arg ARG]... [-- extra...]\n"

func runDaemonStart(args []string) int {
	stateDir := ""
	version := ""
	serveBin := ""
	var extra []string
	seenDashDash := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if seenDashDash {
			extra = append(extra, a)
			continue
		}
		switch {
		case a == "--":
			seenDashDash = true
		case a == "--state-dir" && i+1 < len(args):
			i++
			stateDir = args[i]
		case strings.HasPrefix(a, "--state-dir="):
			stateDir = strings.TrimPrefix(a, "--state-dir=")
		case a == "--version" && i+1 < len(args):
			i++
			version = args[i]
		case strings.HasPrefix(a, "--version="):
			version = strings.TrimPrefix(a, "--version=")
		case a == "--serve-bin" && i+1 < len(args):
			i++
			serveBin = args[i]
		case strings.HasPrefix(a, "--serve-bin="):
			serveBin = strings.TrimPrefix(a, "--serve-bin=")
		case a == "--serve-arg" && i+1 < len(args):
			i++
			extra = append(extra, args[i])
		case strings.HasPrefix(a, "--serve-arg="):
			extra = append(extra, strings.TrimPrefix(a, "--serve-arg="))
		default:
			fmt.Fprintf(os.Stderr, daemonStartUsage)
			return 2
		}
	}
	dir := resolveStateDir(stateDir)
	ver := resolveVersion(version)
	bin, err := resolveServeBin(serveBin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	url, err := daemon.StartWithServeBin(dir, bin, extra, ver)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	fmt.Println(url)
	return 0
}

const daemonStopUsage = "usage: lildax-go daemon stop [--state-dir DIR] [--version V]\n"

func runDaemonStop(args []string) int {
	stateDir := ""
	version := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--state-dir" && i+1 < len(args):
			i++
			stateDir = args[i]
		case strings.HasPrefix(a, "--state-dir="):
			stateDir = strings.TrimPrefix(a, "--state-dir=")
		case a == "--version" && i+1 < len(args):
			i++
			version = args[i]
		case strings.HasPrefix(a, "--version="):
			version = strings.TrimPrefix(a, "--version=")
		default:
			fmt.Fprintf(os.Stderr, daemonStopUsage)
			return 2
		}
	}
	// --version is accepted for symmetry with status/start but intentionally
	// unused: TS stop() signals any healthy server regardless of version,
	// then removes server.json. PID-reuse safety comes from StopProcess.
	_ = version
	daemon.Stop(resolveStateDir(stateDir))
	return 0
}

const daemonHeartbeatUsage = "usage: lildax-go daemon heartbeat --id ID [--state-dir DIR] [--interval DURATION] [--once]\n"

func runDaemonHeartbeat(args []string) int {
	stateDir := ""
	id := ""
	intervalStr := ""
	once := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--state-dir" && i+1 < len(args):
			i++
			stateDir = args[i]
		case strings.HasPrefix(a, "--state-dir="):
			stateDir = strings.TrimPrefix(a, "--state-dir=")
		case a == "--id" && i+1 < len(args):
			i++
			id = args[i]
		case strings.HasPrefix(a, "--id="):
			id = strings.TrimPrefix(a, "--id=")
		case a == "--interval" && i+1 < len(args):
			i++
			intervalStr = args[i]
		case strings.HasPrefix(a, "--interval="):
			intervalStr = strings.TrimPrefix(a, "--interval=")
		case a == "--once":
			once = true
		default:
			fmt.Fprintf(os.Stderr, daemonHeartbeatUsage)
			return 2
		}
	}
	if id == "" {
		fmt.Fprintf(os.Stderr, daemonHeartbeatUsage)
		return 2
	}
	interval := daemon.HeartbeatInterval
	if intervalStr != "" {
		d, err := time.ParseDuration(intervalStr)
		if err != nil || d <= 0 {
			fmt.Fprintf(os.Stderr, daemonHeartbeatUsage)
			return 2
		}
		interval = d
	}
	dir := resolveStateDir(stateDir)
	// Caller-owned loop (no goroutine in lib): mirror TS register()
	// heartbeat which SIGTERMs self when the file no longer holds id.
	// Here exit non-zero signals takeover; --once does a single check.
	if once {
		if daemon.ShouldSelfTerminate(dir, id) {
			return 1
		}
		return 0
	}
	for {
		if daemon.ShouldSelfTerminate(dir, id) {
			return 1
		}
		time.Sleep(interval)
	}
}

func runDaemon(args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(os.Stderr, "usage: lildax-go daemon (status|start|stop|heartbeat) [...]\n")
		return 2
	}
	switch args[0] {
	case "status":
		return runDaemonStatus(args[1:])
	case "start":
		return runDaemonStart(args[1:])
	case "stop":
		return runDaemonStop(args[1:])
	case "heartbeat":
		return runDaemonHeartbeat(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "usage: lildax-go daemon (status|start|stop|heartbeat) [...]\n")
		return 2
	}
}

// scriptDir mirrors path.dirname(realpath(lildax.cjs)) when the Go binary
// sits next to lildax.cjs. When OPENCODE_GO_BIN points elsewhere the exe dir
// is wrong, so lildax.cjs hands off its own directory via OPENCODE_CJS_DIR.
func scriptDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe)
}

// walkRoot is the findBinary() walk root: OPENCODE_CJS_DIR (cjs→Go dir
// hand-off) when set, else the Go binary's own directory. It covers both the
// cached .lildax lookup and the FindBinary walk-up in ResolveTarget. It is
// only for binary lookup, never for state-dir resolution. When the Go binary
// is a sibling copy next to lildax.cjs both sources agree, so behavior is
// unchanged.
func walkRoot() string {
	if v := os.Getenv("OPENCODE_CJS_DIR"); v != "" {
		return v
	}
	return scriptDir()
}

func runTarget(args []string) int {
	target, _, err := launcher.ResolveTarget(walkRoot())
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	return launcher.Run(target, args)
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage: lildax-go [run [args...]] | names [--json] | daemon (status|start|stop|heartbeat) [...] | help\n")
}

func run(args []string) int {
	if len(args) == 0 {
		return runTarget(nil)
	}
	switch args[0] {
	case "run":
		return runTarget(args[1:])
	case "names":
		return runNames(args[1:])
	case "daemon":
		return runDaemon(args[1:])
	case "help":
		usage()
		return 0
	default:
		// Default when no subcommand: mirror lildax.cjs run(resolved)
		// with the raw argv passed through to the platform binary.
		return runTarget(args)
	}
}

func main() {
	os.Exit(run(os.Args[1:]))
}
