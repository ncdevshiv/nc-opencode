// Package launcher mirrors packages/cli/bin/lildax.cjs.
//
// TS remains authoritative for distribution layout. This package ports the
// launcher-side mechanics only:
//   - OPENCODE_BIN_PATH override
//   - platform/arch/musl/baseline candidate matrix
//   - supportsAvx2 via /proc/cpuinfo, sysctl, IsProcessorFeaturePresent
//   - stdio inherit + signal forwarding with exit propagation (3 POSIX:
//     SIGINT/SIGTERM/SIGHUP; 2 Windows: Interrupt/SIGTERM)
package launcher

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Platform mirrors {darwin,linux,win32} mapping in lildax.cjs.
func Platform() string {
	switch runtime.GOOS {
	case "darwin":
		return "darwin"
	case "linux":
		return "linux"
	case "windows":
		return "windows"
	default:
		return runtime.GOOS
	}
}

// Arch mirrors {x64,arm64,arm} mapping. Node x64 == Go amd64.
func Arch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	case "arm64":
		return "arm64"
	case "arm":
		return "arm"
	default:
		return runtime.GOARCH
	}
}

// Base returns "@opencode-ai/cli-<platform>-<arch>".
func Base() string {
	return "@opencode-ai/cli-" + Platform() + "-" + Arch()
}

// BinaryName mirrors platform === "windows" ? "lildax.exe" : "lildax".
func BinaryName() string {
	if Platform() == "windows" {
		return "lildax.exe"
	}
	return "lildax"
}

// SupportsAvx2 mirrors supportsAvx2() in lildax.cjs. The injectable readers
// keep the pure matrix testable; the public SupportsAvx2 wires the OS.
func SupportsAvx2() bool {
	if Arch() != "x64" {
		return false
	}
	switch Platform() {
	case "linux":
		return supportsAvx2Linux()
	case "darwin":
		return supportsAvx2Darwin()
	case "windows":
		return supportsAvx2Windows()
	default:
		return false
	}
}

func supportsAvx2Linux() bool {
	data, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return false
	}
	return avx2InCPUInfo(string(data))
}

func supportsAvx2Darwin() bool {
	// Mirrors spawnSync timeout:1500 in lildax.cjs. Timeout/Hang counts as
	// no-AVX2 (false), never an error.
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sysctl", "-n", "hw.optional.avx2_0")
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "1"
}

// CandidateNames mirrors the names IIFE in lildax.cjs.
func CandidateNames(arch, platform string, baseline, musl bool) []string {
	base := "@opencode-ai/cli-" + platform + "-" + arch
	if platform == "linux" {
		if musl {
			if arch == "x64" {
				if baseline {
					return []string{base + "-baseline-musl", base + "-musl", base + "-baseline", base}
				}
				return []string{base + "-musl", base + "-baseline-musl", base, base + "-baseline"}
			}
			return []string{base + "-musl", base}
		}
		if arch == "x64" {
			if baseline {
				return []string{base + "-baseline", base, base + "-baseline-musl", base + "-musl"}
			}
			return []string{base, base + "-baseline", base + "-musl", base + "-baseline-musl"}
		}
		return []string{base, base + "-musl"}
	}
	if arch == "x64" {
		if baseline {
			return []string{base + "-baseline", base}
		}
		return []string{base, base + "-baseline"}
	}
	return []string{base}
}

// Names returns the candidate package names for this host.
func Names() []string {
	baseline := Arch() == "x64" && !SupportsAvx2()
	return CandidateNames(Arch(), Platform(), baseline, detectMusl())
}

// IsBaseline reports whether this host needs the baseline (non-AVX2) build.
// It mirrors the baseline term in Names(): x64 without AVX2.
func IsBaseline() bool {
	return Arch() == "x64" && !SupportsAvx2()
}

// IsMusl reports whether this host uses musl libc. It mirrors the musl term
// in Names() for the lildax-go names --json parity output.
func IsMusl() bool {
	return detectMusl()
}

func detectMusl() bool {
	if Platform() != "linux" {
		return false
	}
	if _, err := os.Stat("/etc/alpine-release"); err == nil {
		return true
	}
	// TS lildax.cjs runs ldd without a timeout; Go bounds the probe with a
	// 3s timeout so a hung ldd cannot stall startup. Timeout counts as
	// non-musl (false), never an error.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ldd", "--version").CombinedOutput()
	if err != nil && len(out) == 0 {
		return false
	}
	return muslInLddOutput(string(out))
}

// FindBinary mirrors findBinary(): walk up from startDir looking for
// node_modules/<name>/bin/<binary>.
func FindBinary(startDir string, names []string, binary string) string {
	current := startDir
	for {
		modules := filepath.Join(current, "node_modules")
		if st, err := os.Stat(modules); err == nil && st.IsDir() {
			for _, name := range names {
				candidate := filepath.Join(modules, name, "bin", binary)
				if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
					return candidate
				}
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return ""
		}
		current = parent
	}
}

// ResolveTarget mirrors the resolved lookup: $OPENCODE_BIN_PATH, then the
// cached .lildax file next to the script, then findBinary().
func ResolveTarget(scriptDir string) (string, []string, error) {
	names := Names()
	binary := BinaryName()
	if envPath := os.Getenv("OPENCODE_BIN_PATH"); envPath != "" {
		return envPath, names, nil
	}
	cached := filepath.Join(scriptDir, ".lildax")
	// Mirrors fs.existsSync(cached) ? cached : findBinary(scriptDir): the
	// cache entry itself is executed when present.
	if _, err := os.Stat(cached); err == nil {
		return cached, names, nil
	}
	if resolved := FindBinary(scriptDir, names, binary); resolved != "" {
		return resolved, names, nil
	}
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = `"` + n + `"`
	}
	return "", names, fmt.Errorf(
		"It seems that your package manager failed to install the right lildax CLI package. Try manually installing %s package",
		strings.Join(quoted, " or "),
	)
}

// Run mirrors run(target): spawn with stdio inherit, forward signals (3 POSIX,
// 2 Windows), propagate signal exits, else exit with the code.
// It returns the process exit code for testability; main should os.Exit on it.
func Run(target string, args []string) int {
	cmd := exec.Command(target, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	restore := forwardSignals(cmd)
	defer restore()
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	err := cmd.Wait()
	// restore is idempotent (sync.Once): explicit call here plus the defer
	// above is safe and never closes the channel twice.
	restore()
	if err == nil {
		return 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		if status, ok := exitStatus(exitErr); ok {
			if status.Signaled() {
				// Mirror process.kill(process.pid, signal): re-raise so the
				// launcher dies with the same signal.
				_ = raiseSelf(status.Signal())
				return 128 + int(status.Signal())
			}
			return status.ExitCode()
		}
		return 1
	}
	fmt.Fprintln(os.Stderr, err.Error())
	return 1
}
