package launcher

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

func TestCandidateNamesLinux(t *testing.T) {
	base := "@opencode-ai/cli-linux-x64"
	cases := []struct {
		name     string
		baseline bool
		musl     bool
		want     []string
	}{
		{"gnu-modern", false, false, []string{base, base + "-baseline", base + "-musl", base + "-baseline-musl"}},
		{"gnu-baseline", true, false, []string{base + "-baseline", base, base + "-baseline-musl", base + "-musl"}},
		{"musl-modern", false, true, []string{base + "-musl", base + "-baseline-musl", base, base + "-baseline"}},
		{"musl-baseline", true, true, []string{base + "-baseline-musl", base + "-musl", base + "-baseline", base}},
	}
	for _, tc := range cases {
		if got := CandidateNames("x64", "linux", tc.baseline, tc.musl); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s = %v, want %v", tc.name, got, tc.want)
		}
	}
	arm := "@opencode-ai/cli-linux-arm64"
	if got := CandidateNames("arm64", "linux", false, false); !reflect.DeepEqual(got, []string{arm, arm + "-musl"}) {
		t.Fatalf("arm64 gnu = %v", got)
	}
	if got := CandidateNames("arm64", "linux", false, true); !reflect.DeepEqual(got, []string{arm + "-musl", arm}) {
		t.Fatalf("arm64 musl = %v", got)
	}
}

func TestCandidateNamesNonLinux(t *testing.T) {
	base := "@opencode-ai/cli-darwin-x64"
	if got := CandidateNames("x64", "darwin", false, false); !reflect.DeepEqual(got, []string{base, base + "-baseline"}) {
		t.Fatalf("darwin modern = %v", got)
	}
	if got := CandidateNames("x64", "darwin", true, false); !reflect.DeepEqual(got, []string{base + "-baseline", base}) {
		t.Fatalf("darwin baseline = %v", got)
	}
	arm := "@opencode-ai/cli-darwin-arm64"
	if got := CandidateNames("arm64", "darwin", false, false); !reflect.DeepEqual(got, []string{arm}) {
		t.Fatalf("darwin arm64 = %v", got)
	}
}

func TestAvx2CPUInfo(t *testing.T) {
	if !avx2InCPUInfo("flags\t: fpu avx2 sse\n") {
		t.Fatal("should detect avx2 token")
	}
	if !avx2InCPUInfo("flags: AVX2\n") {
		t.Fatal("match should be case-insensitive")
	}
	if avx2InCPUInfo("flags: avx512 sse\n") {
		t.Fatal("avx512 must not match avx2")
	}
	if avx2InCPUInfo("") {
		t.Fatal("empty must not match")
	}
	if muslInLddOutput("ldd (GNU libc) 2.38") {
		t.Fatal("glibc must not count as musl")
	}
	if !muslInLddOutput("musl libc (x86_64)") {
		t.Fatal("musl output should match")
	}
}

func TestFindBinaryWalksUp(t *testing.T) {
	root := t.TempDir()
	names := []string{"@opencode-ai/cli-test-x64"}
	binary := "lildax"
	if Arch() == "x64" {
		// keep names as-is; binary name depends on host
		binary = BinaryName()
	}
	target := filepath.Join(root, "node_modules", names[0], "bin", binary)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FindBinary(deep, names, binary); got != target {
		t.Fatalf("find = %q want %q", got, target)
	}
	if got := FindBinary(t.TempDir(), names, binary); got != "" {
		t.Fatalf("missing should be empty, got %q", got)
	}
}

func TestResolveTargetEnvOverride(t *testing.T) {
	t.Setenv("OPENCODE_BIN_PATH", "/tmp/custom-lildax")
	got, names, err := ResolveTarget(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got != "/tmp/custom-lildax" {
		t.Fatalf("env override = %q", got)
	}
	if len(names) == 0 {
		t.Fatal("names should not be empty")
	}
}

func TestBaseAndBinaryNonEmpty(t *testing.T) {
	if Base() == "" || BinaryName() == "" {
		t.Fatal("base/binary must be non-empty")
	}
}

// exitCommand returns a target+args pair that exits with want on this host.
func exitCommand(want int) (string, []string) {
	if runtime.GOOS == "windows" {
		if want == 0 {
			return "cmd", []string{"/c", "exit", "0"}
		}
		return "cmd", []string{"/c", "exit", "1"}
	}
	if want == 0 {
		return "true", nil
	}
	return "false", nil
}

func TestRunSuccessNoPanic(t *testing.T) {
	// Success path calls restore() explicitly after Wait and again via
	// defer; a non-idempotent restore panics with close of closed channel.
	// This test proves the flagship Run path does not panic.
	target, args := exitCommand(0)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Run panicked: %v", r)
		}
	}()
	if code := Run(target, args); code != 0 {
		t.Fatalf("Run success = %d, want 0", code)
	}
}

func TestRunExitPropagation(t *testing.T) {
	target, args := exitCommand(1)
	if code := Run(target, args); code == 0 {
		t.Fatal("Run failure should propagate a non-zero exit code")
	}
}

func TestRunMissingBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-lildax-binary-xyz")
	if code := Run(missing, nil); code != 1 {
		t.Fatalf("Run missing binary = %d, want 1", code)
	}
}
