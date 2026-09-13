package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ncdevshiv/nc-opencode/go/launcher/daemon"
	"github.com/ncdevshiv/nc-opencode/go/launcher/launcher"
)

func TestNamesJSONShape(t *testing.T) {
	out := buildNamesOutput()
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"platform", "arch", "baseline", "musl", "candidates"} {
		if _, ok := decoded[key]; !ok {
			t.Fatalf("names JSON missing key %q: %s", key, data)
		}
	}
	if out.Platform != launcher.Platform() || out.Arch != launcher.Arch() {
		t.Fatalf("platform/arch mismatch: %+v", out)
	}
	if out.Baseline != launcher.IsBaseline() || out.Musl != launcher.IsMusl() {
		t.Fatalf("baseline/musl mismatch: %+v", out)
	}
	if len(out.Candidates) == 0 {
		t.Fatal("candidates must not be empty")
	}
	for i, c := range out.Candidates {
		if c != launcher.Names()[i] {
			t.Fatalf("candidate %d = %q, want %q", i, c, launcher.Names()[i])
		}
	}
}

func TestDaemonStatusMissingDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "no-such-state-dir")
	if url, ok := daemon.Status(dir, "local"); ok || url != "" {
		t.Fatalf("missing registration should be (\"\", false), got %q %v", url, ok)
	}
	if code := run([]string{"daemon", "status", "--state-dir", dir}); code != 1 {
		t.Fatalf("daemon status missing dir = %d, want 1", code)
	}
}

func TestResolveStateDirPrecedence(t *testing.T) {
	t.Setenv("OPENCODE_STATE_DIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("OPENCODE_TEST_HOME", "")

	flag := filepath.Join(t.TempDir(), "flag")
	t.Setenv("OPENCODE_STATE_DIR", filepath.Join(t.TempDir(), "env"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "xdg"))
	if got := resolveStateDir(flag); got != flag {
		t.Fatalf("flag should win, got %q", got)
	}

	envDir := filepath.Join(t.TempDir(), "env-only")
	t.Setenv("OPENCODE_STATE_DIR", envDir)
	if got := resolveStateDir(""); got != envDir {
		t.Fatalf("env should win over xdg, got %q", got)
	}

	t.Setenv("OPENCODE_STATE_DIR", "")
	xdg := filepath.Join(t.TempDir(), "xdg-state")
	t.Setenv("XDG_STATE_HOME", xdg)
	if got := resolveStateDir(""); got != filepath.Join(xdg, "opencode") {
		t.Fatalf("xdg fallback = %q", got)
	}

	t.Setenv("XDG_STATE_HOME", "")
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("OPENCODE_TEST_HOME", home)
	if got := resolveStateDir(""); got != filepath.Join(home, ".local", "state", "opencode") {
		t.Fatalf("home fallback = %q", got)
	}
}

func TestDaemonUsage(t *testing.T) {
	if code := run([]string{"daemon"}); code != 2 {
		t.Fatalf("daemon without subcommand = %d, want 2", code)
	}
	if code := run([]string{"daemon", "status", "--bogus"}); code != 2 {
		t.Fatalf("daemon status bad flag = %d, want 2", code)
	}
	if code := run([]string{"daemon", "start", "--bogus"}); code != 2 {
		t.Fatalf("daemon start bad flag = %d, want 2", code)
	}
	if code := run([]string{"daemon", "stop", "--bogus"}); code != 2 {
		t.Fatalf("daemon stop bad flag = %d, want 2", code)
	}
	if code := run([]string{"daemon", "heartbeat"}); code != 2 {
		t.Fatalf("daemon heartbeat without --id = %d, want 2", code)
	}
	if code := run([]string{"daemon", "bogus"}); code != 2 {
		t.Fatalf("daemon bogus subcommand = %d, want 2", code)
	}
}

func TestWalkRootPrefersCjsDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OPENCODE_CJS_DIR", dir)
	if got := walkRoot(); got != dir {
		t.Fatalf("walkRoot with OPENCODE_CJS_DIR = %q, want %q", got, dir)
	}
	t.Setenv("OPENCODE_CJS_DIR", "")
	if got := walkRoot(); got != scriptDir() {
		t.Fatalf("walkRoot fallback = %q, want scriptDir %q", got, scriptDir())
	}
}

func TestWalkRootResolvesFixtureWhenBinElsewhere(t *testing.T) {
	t.Setenv("OPENCODE_BIN_PATH", "")
	cjsDir := t.TempDir()
	elsewhere := t.TempDir()
	names := launcher.Names()
	binary := launcher.BinaryName()
	fixture := filepath.Join(cjsDir, "node_modules", names[0], "bin", binary)
	if err := os.MkdirAll(filepath.Dir(fixture), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	// GO_BIN elsewhere + cjs dir with fixture still resolves via hand-off.
	t.Setenv("OPENCODE_CJS_DIR", cjsDir)
	got, _, err := launcher.ResolveTarget(walkRoot())
	if err != nil {
		t.Fatal(err)
	}
	if got != fixture {
		t.Fatalf("ResolveTarget(walkRoot) = %q, want %q", got, fixture)
	}
	// The GO_BIN dir itself has no fixture: exe-dir walk alone would miss.
	if resolved := launcher.FindBinary(elsewhere, names, binary); resolved != "" {
		t.Fatalf("elsewhere walk should miss, got %q", resolved)
	}
	// Sibling-copy flow: same dir => same result without the hand-off.
	if got := launcher.FindBinary(cjsDir, names, binary); got != fixture {
		t.Fatalf("sibling walk = %q, want %q", got, fixture)
	}
}

func TestResolveStateDirIgnoresCjsDir(t *testing.T) {
	t.Setenv("OPENCODE_STATE_DIR", "")
	t.Setenv("XDG_STATE_HOME", "")
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("OPENCODE_TEST_HOME", home)
	t.Setenv("OPENCODE_CJS_DIR", filepath.Join(t.TempDir(), "cjs-elsewhere"))
	want := filepath.Join(home, ".local", "state", "opencode")
	if got := resolveStateDir(""); got != want {
		t.Fatalf("state dir must ignore OPENCODE_CJS_DIR, got %q want %q", got, want)
	}
}

func TestHelpDispatchForwardsDashFlags(t *testing.T) {
	if code := run([]string{"help"}); code != 0 {
		t.Fatalf("help = %d, want 0", code)
	}
	// Bare -h/--help must forward to the platform binary like lildax.cjs
	// passthrough, not show launcher help. With a bogus OPENCODE_BIN_PATH
	// the forward attempt fails with 1, proving it did not take the help
	// branch which returns 0.
	t.Setenv("OPENCODE_BIN_PATH", filepath.Join(t.TempDir(), "no-such-lildax-binary-xyz"))
	t.Setenv("OPENCODE_CJS_DIR", "")
	if code := run([]string{"--help"}); code != 1 {
		t.Fatalf("--help forward = %d, want 1 (forward, not launcher help 0)", code)
	}
	if code := run([]string{"-h"}); code != 1 {
		t.Fatalf("-h forward = %d, want 1 (forward, not launcher help 0)", code)
	}
}

func healthyTestServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"healthy": true})
	}))
}

func TestDaemonStartReuse(t *testing.T) {
	srv := healthyTestServer()
	defer srv.Close()
	dir := t.TempDir()
	ver := "cli-reuse-1.0.0"
	versioned := ver
	reg := daemon.Registration{URL: srv.URL, PID: os.Getpid()}
	reg.Version = &versioned
	if err := daemon.WriteRegistration(dir, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := daemon.Password(dir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	// Compatible + compiled --serve-bin reuses without spawning.
	fakeBin := filepath.Join(t.TempDir(), "fake-lildax")
	if code := run([]string{"daemon", "start", "--state-dir", dir, "--version", ver, "--serve-bin", fakeBin}); code != 0 {
		t.Fatalf("daemon start reuse = %d, want 0", code)
	}
}

func TestDaemonStartBunFails(t *testing.T) {
	dir := t.TempDir()
	if code := run([]string{"daemon", "start", "--state-dir", dir, "--version", "v1", "--serve-bin", "bun"}); code != 1 {
		t.Fatalf("daemon start bun = %d, want 1", code)
	}
}

func TestDaemonStartMissingBinFails(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(t.TempDir(), "no-such-serve-bin-xyz")
	t.Setenv("OPENCODE_SERVE_BIN", "")
	t.Setenv("OPENCODE_BIN_PATH", missing)
	t.Setenv("OPENCODE_CJS_DIR", t.TempDir())
	if code := run([]string{"daemon", "start", "--state-dir", dir, "--version", "v1", "--serve-bin", missing}); code != 1 {
		t.Fatalf("daemon start missing bin = %d, want 1", code)
	}
}

func TestDaemonStartServeBinPrecedence(t *testing.T) {
	srv := healthyTestServer()
	defer srv.Close()
	dir := t.TempDir()
	ver := "precedence-1.0.0"
	versioned := ver
	reg := daemon.Registration{URL: srv.URL, PID: os.Getpid()}
	reg.Version = &versioned
	if err := daemon.WriteRegistration(dir, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := daemon.Password(dir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	// --serve-bin flag wins over OPENCODE_SERVE_BIN env.
	t.Setenv("OPENCODE_SERVE_BIN", "bun")
	flagBin := filepath.Join(t.TempDir(), "flag-lildax")
	if code := run([]string{"daemon", "start", "--state-dir", dir, "--version", ver, "--serve-bin", flagBin}); code != 0 {
		t.Fatalf("flag should win over env bun, got %d want 0", code)
	}
	// Env wins over ResolveTarget fallback: env compiled reuses.
	t.Setenv("OPENCODE_SERVE_BIN", flagBin)
	t.Setenv("OPENCODE_BIN_PATH", "")
	t.Setenv("OPENCODE_CJS_DIR", t.TempDir())
	if code := run([]string{"daemon", "start", "--state-dir", dir, "--version", ver}); code != 0 {
		t.Fatalf("env serveBin should reuse, got %d want 0", code)
	}
}

func TestDaemonStopMissingAndStale(t *testing.T) {
	dir := t.TempDir()
	if code := run([]string{"daemon", "stop", "--state-dir", dir}); code != 0 {
		t.Fatalf("daemon stop missing = %d, want 0", code)
	}
	staleDir := t.TempDir()
	if err := daemon.WriteRegistration(staleDir, daemon.Registration{URL: "http://127.0.0.1:1", PID: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := daemon.Password(staleDir, "x"); err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"daemon", "stop", "--state-dir", staleDir}); code != 0 {
		t.Fatalf("daemon stop stale = %d, want 0", code)
	}
	if _, err := os.Stat(filepath.Join(staleDir, "server.json")); !os.IsNotExist(err) {
		t.Fatalf("stale stop should remove server.json, stat err = %v", err)
	}
	// --version is accepted but unused (TS stop ignores version).
	if code := run([]string{"daemon", "stop", "--state-dir", t.TempDir(), "--version", "anything"}); code != 0 {
		t.Fatalf("daemon stop --version = %d, want 0", code)
	}
}

func TestDaemonHeartbeatOnce(t *testing.T) {
	dir := t.TempDir()
	id, err := daemon.Register(dir, "http://127.0.0.1:9", "v1", 123)
	if err != nil {
		t.Fatal(err)
	}
	if code := run([]string{"daemon", "heartbeat", "--state-dir", dir, "--id", id, "--once"}); code != 0 {
		t.Fatalf("heartbeat --once owned = %d, want 0", code)
	}
	if code := run([]string{"daemon", "heartbeat", "--state-dir", dir, "--id", "someone-else", "--once"}); code != 1 {
		t.Fatalf("heartbeat --once foreign = %d, want 1", code)
	}
	missing := filepath.Join(t.TempDir(), "no-such-dir")
	if code := run([]string{"daemon", "heartbeat", "--state-dir", missing, "--id", id, "--once"}); code != 1 {
		t.Fatalf("heartbeat --once missing = %d, want 1", code)
	}
	if code := run([]string{"daemon", "heartbeat", "--state-dir", dir, "--id", id, "--once", "--interval", "10s"}); code != 0 {
		t.Fatalf("heartbeat --once with interval = %d, want 0", code)
	}
	if code := run([]string{"daemon", "heartbeat", "--state-dir", dir, "--id", id, "--once", "--interval", "bogus"}); code != 2 {
		t.Fatalf("heartbeat bad interval = %d, want 2", code)
	}
}

func TestResolveServeBinEnv(t *testing.T) {
	t.Setenv("OPENCODE_SERVE_BIN", "/tmp/custom-serve")
	got, err := resolveServeBin("")
	if err != nil || got != "/tmp/custom-serve" {
		t.Fatalf("env serveBin = %q %v, want %q", got, err, "/tmp/custom-serve")
	}
	t.Setenv("OPENCODE_SERVE_BIN", "")
	got, err = resolveServeBin("/tmp/flag-serve")
	if err != nil || got != "/tmp/flag-serve" {
		t.Fatalf("flag serveBin = %q %v, want %q", got, err, "/tmp/flag-serve")
	}
}
