package daemon

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func strptr(s string) *string { return &s }

func TestRegistrationJSONRoundTrip(t *testing.T) {
	id := "123e4567-e89b-42d3-a456-426614174000"
	ver := "2.0.0"
	r := Registration{ID: &id, Version: &ver, URL: "http://127.0.0.1:4096", PID: 1234}
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back Registration
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !SameRegistration(r, back) {
		t.Fatalf("round-trip mismatch: %+v vs %+v", r, back)
	}
	// Optional fields may be absent.
	var minimal Registration
	if err := json.Unmarshal([]byte(`{"url":"http://x","pid":1}`), &minimal); err != nil {
		t.Fatal(err)
	}
	if minimal.ID != nil || minimal.Version != nil {
		t.Fatalf("optional fields should be nil: %+v", minimal)
	}
	if err := minimal.Validate(); err != nil {
		t.Fatal(err)
	}
	// PID must be > 0 like Schema.isGreaterThan(0).
	if err := (Registration{URL: "http://x", PID: 0}).Validate(); err == nil {
		t.Fatal("expected pid 0 to fail validation")
	}
	if err := (Registration{PID: 1}).Validate(); err == nil {
		t.Fatal("expected empty url to fail validation")
	}
	// SameRegistration distinguishes every field.
	other := r
	other.PID = 9999
	if SameRegistration(r, other) {
		t.Fatal("pid change should break equality")
	}
}

func TestPasswordAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	first, err := Password(dir)
	if err != nil {
		t.Fatal(err)
	}
	if first == "" {
		t.Fatal("expected generated password")
	}
	raw, err := base64.RawURLEncoding.DecodeString(first)
	if err != nil {
		t.Fatalf("password is not base64url: %v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("expected 32 random bytes, got %d", len(raw))
	}
	second, err := Password(dir)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatal("existing password should be reused")
	}
	stored, err := Password(dir, "explicit-value")
	if err != nil {
		t.Fatal(err)
	}
	if stored != "explicit-value" {
		t.Fatalf("explicit value not stored: %q", stored)
	}
	// No tmp leftovers.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("tmp leftover: %s", e.Name())
		}
	}
}

func TestWriteRegistrationAtomic(t *testing.T) {
	dir := t.TempDir()
	id := "owner-1"
	ver := "9.9.9"
	if err := WriteRegistration(dir, Registration{ID: &id, Version: &ver, URL: "http://127.0.0.1:1", PID: 4242}); err != nil {
		t.Fatal(err)
	}
	back, err := ReadRegistration(dir)
	if err != nil {
		t.Fatal(err)
	}
	if back.PID != 4242 || back.URL != "http://127.0.0.1:1" || back.ID == nil || *back.ID != id {
		t.Fatalf("unexpected registration: %+v", back)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("tmp leftover: %s", e.Name())
		}
	}
	if got := filepath.Base(ServerFile(dir)); got != "server.json" {
		t.Fatalf("server file name: %s", got)
	}
	if got := filepath.Base(PasswordFile(dir)); got != "password" {
		t.Fatalf("password file name: %s", got)
	}
}

func TestHealthyAndCompatibleWithTestServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"healthy": true})
	}))
	defer srv.Close()

	dir := t.TempDir()
	ver := "2.0.0-test"
	reg := Registration{URL: srv.URL, PID: os.Getpid()}
	reg.Version = &ver
	if err := WriteRegistration(dir, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(dir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	got, err := Healthy(dir)
	if err != nil {
		t.Fatalf("healthy failed: %v", err)
	}
	if got.URL != srv.URL {
		t.Fatalf("url mismatch: %q", got.URL)
	}
	if _, err := Compatible(dir, ver); err != nil {
		t.Fatalf("compatible failed: %v", err)
	}
	if _, err := Compatible(dir, "other"); err == nil {
		t.Fatal("expected version mismatch to fail")
	}
}

func TestHealthyUnhealthyBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]bool{"healthy": false})
	}))
	defer srv.Close()
	dir := t.TempDir()
	if err := WriteRegistration(dir, Registration{URL: srv.URL, PID: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(dir, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := Healthy(dir); err == nil {
		t.Fatal("expected unhealthy body to fail")
	}
}

func TestHeartbeatAndFinalizerHelpers(t *testing.T) {
	dir := t.TempDir()
	id, err := Register(dir, "http://127.0.0.1:9", "v1", 123)
	if err != nil {
		t.Fatal(err)
	}
	if id == "" {
		t.Fatal("expected owner id")
	}
	if ShouldSelfTerminate(dir, id) {
		t.Fatal("owner should not self-terminate")
	}
	if !ShouldSelfTerminate(dir, "someone-else") {
		t.Fatal("foreign id should self-terminate")
	}
	UnregisterIfOwned(dir, "someone-else")
	if _, err := ReadRegistration(dir); err != nil {
		t.Fatalf("foreign unregister must not remove: %v", err)
	}
	UnregisterIfOwned(dir, id)
	if _, err := os.Stat(ServerFile(dir)); !os.IsNotExist(err) {
		t.Fatal("owned unregister should remove server.json")
	}
	if !ShouldSelfTerminate(dir, id) {
		t.Fatal("missing file should self-terminate")
	}
}

func TestStatusMissingRemovesFile(t *testing.T) {
	dir := t.TempDir()
	if url, ok := Status(dir, "v"); ok || url != "" {
		t.Fatalf("missing registration should be (\"\", false), got %q %v", url, ok)
	}
}

func TestIsCompiled(t *testing.T) {
	if IsCompiled("/usr/local/bin/bun") {
		t.Fatal("bun should not count as compiled")
	}
	if !IsCompiled("/usr/local/bin/lildax") {
		t.Fatal("lildax should count as compiled")
	}
	if !IsCompiled(`C:\tools\lildax.exe`) {
		t.Fatal("lildax.exe should count as compiled")
	}
}

func TestAuthHeaderEmpty(t *testing.T) {
	// Mirrors ServerAuth.header returning undefined for falsy passwords.
	if got := AuthHeader(""); got != "" {
		t.Fatalf("empty password should yield no header, got %q", got)
	}
	if got := AuthHeader("s3cret"); !strings.HasPrefix(got, "Basic ") {
		t.Fatalf("non-empty password should yield Basic header, got %q", got)
	}
}

func TestErrorStringsMatchTS(t *testing.T) {
	// Byte-identical prefixes to daemon.ts healthy/compatible/start errors.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]bool{"healthy": false})
	}))
	defer srv.Close()
	dir := t.TempDir()
	if err := WriteRegistration(dir, Registration{URL: srv.URL, PID: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(dir, "x"); err != nil {
		t.Fatal(err)
	}
	_, err := Healthy(dir)
	if err == nil || err.Error() != "Registered server is not healthy" {
		t.Fatalf("healthy error = %v, want %q", err, "Registered server is not healthy")
	}
	// Version mismatch against a healthy server must match daemon.ts exactly.
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]bool{"healthy": true})
	}))
	defer good.Close()
	ver := "1.0.0"
	if err := WriteRegistration(dir, Registration{Version: &ver, URL: good.URL, PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	_, err = Compatible(dir, "other")
	if err == nil || err.Error() != "Registered server version does not match the client" {
		t.Fatalf("compatible error = %v, want %q", err, "Registered server version does not match the client")
	}
}

// healthyServer starts an httptest server that always answers healthy:true,
// ignoring auth like the test handlers above (auth is exercised separately).
func healthyServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"healthy": true})
	}))
}

func TestStartWithServeBinReuse(t *testing.T) {
	srv := healthyServer()
	defer srv.Close()
	dir := t.TempDir()
	ver := "reuse-1.0.0"
	reg := Registration{URL: srv.URL, PID: os.Getpid()}
	reg.Version = &ver
	if err := WriteRegistration(dir, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(dir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	// Compatible + compiled serveBin reuses without spawning: a missing
	// binary path still succeeds because spawn is never attempted.
	url, err := StartWithServeBin(dir, filepath.Join(t.TempDir(), "no-such-serve-bin"), nil, ver)
	if err != nil {
		t.Fatalf("reuse failed: %v", err)
	}
	if url != srv.URL {
		t.Fatalf("reuse url = %q, want %q", url, srv.URL)
	}
}

func TestStartWithServeBinBunFailsFast(t *testing.T) {
	dir := t.TempDir()
	// No compatible server; bun serveBin mirrors TS "Failed to resolve CLI
	// entrypoint" without spawning or polling.
	if _, err := StartWithServeBin(dir, "bun", nil, "v1"); err == nil || err.Error() != "Failed to resolve CLI entrypoint" {
		t.Fatalf("bun serveBin error = %v, want %q", err, "Failed to resolve CLI entrypoint")
	}
}

func TestStartWithServeBinMissingBinFails(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(t.TempDir(), "no-such-serve-bin-xyz")
	if _, err := StartWithServeBin(dir, missing, nil, "v1"); err == nil || !strings.HasPrefix(err.Error(), "Failed to start server") {
		t.Fatalf("missing bin error = %v, want prefix %q", err, "Failed to start server")
	}
}

func TestStartFailFastAndReuse(t *testing.T) {
	// Start has no CLI callers (StartWithServeBin is the single lildax-go
	// entry) but is kept for TS daemon.ts parity; cover its fail-fast and
	// compatible-reuse paths. Uses pollCompatible for the spawn poll.
	dir := t.TempDir()
	if _, err := Start(dir, "bun", "", "v1"); err == nil || err.Error() != "Failed to resolve CLI entrypoint" {
		t.Fatalf("Start bun error = %v, want %q", err, "Failed to resolve CLI entrypoint")
	}
	srv := healthyServer()
	defer srv.Close()
	reuseDir := t.TempDir()
	ver := "start-reuse-1.0.0"
	reg := Registration{URL: srv.URL, PID: os.Getpid()}
	reg.Version = &ver
	if err := WriteRegistration(reuseDir, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(reuseDir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	// Compatible + compiled execPath reuses without spawning: a missing
	// binary path still succeeds because spawn is never attempted.
	url, err := Start(reuseDir, filepath.Join(t.TempDir(), "no-such-compiled-bin"), "", ver)
	if err != nil {
		t.Fatalf("Start reuse failed: %v", err)
	}
	if url != srv.URL {
		t.Fatalf("Start reuse url = %q, want %q", url, srv.URL)
	}
}

// buildFakeServeBin compiles a tiny detached helper that writes
// <dir>/server.json with {url,version,pid=self} (no id; Compatible ignores
// id) then sleeps 30s. The URL comes from FAKE_SERVE_* env so the spawned
// child can point at this test's httptest server; health is served by the
// test process, not the child, which is sufficient because Healthy only
// checks HTTP + version, never PID liveness. When FAKE_SERVE_ARGV_FILE is
// set the child also JSON-marshals os.Args[1:] there so spawn-extra-args
// tests can assert extras reached the child.
func buildFakeServeBin(t *testing.T) string {
	t.Helper()
	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "main.go")
	code := "package main\n" +
		"import(\"encoding/json\";\"os\";\"path/filepath\";\"time\")\n" +
		"func main(){\n" +
		"dir:=os.Getenv(\"FAKE_SERVE_DIR\");url:=os.Getenv(\"FAKE_SERVE_URL\");ver:=os.Getenv(\"FAKE_SERVE_VERSION\")\n" +
		"if dir!=\"\"{\n" +
		"_=os.MkdirAll(dir,0755)\n" +
		"m:=map[string]any{\"url\":url,\"version\":ver,\"pid\":os.Getpid()}\n" +
		"data,_:=json.Marshal(m)\n" +
		"_=os.WriteFile(filepath.Join(dir,\"server.json\"),data,0600)\n" +
		"}\n" +
		"if argvFile:=os.Getenv(\"FAKE_SERVE_ARGV_FILE\");argvFile!=\"\"{\n" +
		"argvData,_:=json.Marshal(os.Args[1:])\n" +
		"_=os.WriteFile(argvFile,argvData,0600)\n" +
		"}\n" +
		"time.Sleep(30*time.Second)\n" +
		"}\n"
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "fake-serve")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", out, src)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake serve: %v\n%s", err, data)
	}
	return out
}

func TestStartWithServeBinSpawnSuccess(t *testing.T) {
	srv := healthyServer()
	defer srv.Close()
	dir := t.TempDir()
	if _, err := Password(dir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	fake := buildFakeServeBin(t)
	ver := "spawn-1.0.0"
	t.Setenv("FAKE_SERVE_DIR", dir)
	t.Setenv("FAKE_SERVE_URL", srv.URL)
	t.Setenv("FAKE_SERVE_VERSION", ver)
	// Dead PID registration forces the stale path (StopProcess no-ops on a
	// dead PID) before spawning the fake.
	dead := Registration{URL: "http://127.0.0.1:1", PID: 1 << 30}
	if err := WriteRegistration(dir, dead); err != nil {
		t.Fatal(err)
	}
	url, err := StartWithServeBin(dir, fake, nil, ver)
	if err != nil {
		data, _ := os.ReadFile(ServerFile(dir))
		_, cerr := Compatible(dir, ver)
		// Best-effort cleanup: a spawned child may still be sleeping while
		// holding a Windows file lock on its own exe (TempDir RemoveAll
		// would fail with Access denied). Kill by PID from the file.
		var probe Registration
		if jerr := json.Unmarshal(data, &probe); jerr == nil && probe.PID > 0 {
			if proc, perr := os.FindProcess(probe.PID); perr == nil && proc != nil {
				_ = proc.Kill()
			}
		}
		t.Fatalf("spawn failed: %v (file=%s compatErr=%v)", err, string(data), cerr)
	}
	if url != srv.URL {
		t.Fatalf("spawn url = %q, want %q", url, srv.URL)
	}
	back, err := ReadRegistration(dir)
	if err != nil {
		t.Fatalf("spawn registration unreadable: %v", err)
	}
	if back.URL != srv.URL || back.Version == nil || *back.Version != ver {
		t.Fatalf("spawn registration = %+v", back)
	}
	if back.PID <= 0 || !isRunning(back.PID) {
		t.Fatalf("spawn pid %d should be a live detached child", back.PID)
	}
	// Cleanup: Stop authenticates via Healthy (httptest still live) then
	// SIGTERMs the fake child with PID-reuse safety, and removes the file.
	Stop(dir)
	deadline := time.Now().Add(10 * time.Second)
	for isRunning(back.PID) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if isRunning(back.PID) {
		proc, _ := os.FindProcess(back.PID)
		if proc != nil {
			_ = proc.Kill()
		}
		t.Fatalf("fake serve pid %d still running after Stop", back.PID)
	}
	if _, err := os.Stat(ServerFile(dir)); !os.IsNotExist(err) {
		t.Fatalf("server.json should be removed after Stop, stat err = %v", err)
	}
}

func TestStartWithServeBinExtraArgs(t *testing.T) {
	srv := healthyServer()
	defer srv.Close()
	dir := t.TempDir()
	ver := "extra-1.0.0"
	reg := Registration{URL: srv.URL, PID: os.Getpid()}
	reg.Version = &ver
	if err := WriteRegistration(dir, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(dir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	// Reuse path ignores extra args (no spawn), proving they do not break
	// the compatible fast path.
	url, err := StartWithServeBin(dir, "/tmp/fake-lildax", []string{"--extra", "1"}, ver)
	if err != nil {
		t.Fatalf("reuse with extra args failed: %v", err)
	}
	if url != srv.URL {
		t.Fatalf("reuse url = %q, want %q", url, srv.URL)
	}
}

func TestStartWithServeBinSpawnExtraArgsReachesChild(t *testing.T) {
	srv := healthyServer()
	defer srv.Close()
	dir := t.TempDir()
	if _, err := Password(dir, "s3cret"); err != nil {
		t.Fatal(err)
	}
	fake := buildFakeServeBin(t)
	ver := "extra-spawn-1.0.0"
	t.Setenv("FAKE_SERVE_DIR", dir)
	t.Setenv("FAKE_SERVE_URL", srv.URL)
	t.Setenv("FAKE_SERVE_VERSION", ver)
	argvFile := filepath.Join(t.TempDir(), "argv.json")
	t.Setenv("FAKE_SERVE_ARGV_FILE", argvFile)
	dead := Registration{URL: "http://127.0.0.1:1", PID: 1 << 30}
	if err := WriteRegistration(dir, dead); err != nil {
		t.Fatal(err)
	}
	extras := []string{"--extra", "1", "--flag=special"}
	url, err := StartWithServeBin(dir, fake, extras, ver)
	if err != nil {
		data, _ := os.ReadFile(ServerFile(dir))
		t.Fatalf("spawn with extras failed: %v (file=%s)", err, string(data))
	}
	if url != srv.URL {
		t.Fatalf("spawn url = %q, want %q", url, srv.URL)
	}
	// The fake records os.Args[1:] as JSON; poll briefly for the file.
	var argv []string
	deadline := time.Now().Add(10 * time.Second)
	for {
		data, rerr := os.ReadFile(argvFile)
		if rerr == nil {
			if jerr := json.Unmarshal(data, &argv); jerr == nil && len(argv) > 0 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("argv file never appeared at %s", argvFile)
		}
		time.Sleep(50 * time.Millisecond)
	}
	want := append([]string{"serve", "--register"}, extras...)
	if len(argv) != len(want) {
		t.Fatalf("argv = %q, want %q", argv, want)
	}
	for i := range want {
		if argv[i] != want[i] {
			t.Fatalf("argv = %q, want %q", argv, want)
		}
	}
	back, err := ReadRegistration(dir)
	if err != nil {
		t.Fatalf("spawn registration unreadable: %v", err)
	}
	if back.PID <= 0 || !isRunning(back.PID) {
		t.Fatalf("spawn pid %d should be a live detached child", back.PID)
	}
	Stop(dir)
	deadline = time.Now().Add(10 * time.Second)
	for isRunning(back.PID) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if isRunning(back.PID) {
		proc, _ := os.FindProcess(back.PID)
		if proc != nil {
			_ = proc.Kill()
		}
		t.Fatalf("fake serve pid %d still running after Stop", back.PID)
	}
}

func TestStopMissingAndStale(t *testing.T) {
	// Missing file is a no-op (mirrors fs.remove ignore).
	dir := t.TempDir()
	Stop(dir)
	if _, err := os.Stat(ServerFile(dir)); !os.IsNotExist(err) {
		t.Fatalf("missing Stop should leave no file, stat err = %v", err)
	}
	// Stale (unhealthy) registration is removed without signaling.
	staleDir := t.TempDir()
	if err := WriteRegistration(staleDir, Registration{URL: "http://127.0.0.1:1", PID: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(staleDir, "x"); err != nil {
		t.Fatal(err)
	}
	Stop(staleDir)
	if _, err := os.Stat(ServerFile(staleDir)); !os.IsNotExist(err) {
		t.Fatalf("stale Stop should remove server.json, stat err = %v", err)
	}
}

func TestStopHealthyDeadPIDRemovesFile(t *testing.T) {
	srv := healthyServer()
	defer srv.Close()
	dir := t.TempDir()
	ver := "stop-1.0.0"
	reg := Registration{URL: srv.URL, PID: 1 << 30}
	reg.Version = &ver
	if err := WriteRegistration(dir, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := Password(dir, "x"); err != nil {
		t.Fatal(err)
	}
	// Healthy URL + dead PID: StopProcess signals a dead PID (no-op),
	// poll observes stopped, then Stop removes the file.
	Stop(dir)
	if _, err := os.Stat(ServerFile(dir)); !os.IsNotExist(err) {
		t.Fatalf("healthy Stop should remove server.json, stat err = %v", err)
	}
}

func TestStopProcessSameGuardNoSignal(t *testing.T) {
	srv := healthyServer()
	defer srv.Close()
	dir := t.TempDir()
	if _, err := Password(dir, "x"); err != nil {
		t.Fatal(err)
	}
	fake := buildFakeServeBin(t)
	throwaway := t.TempDir()
	// Sleeper child: writes to throwaway dir, sleeps 30s. Its PID is live.
	cmd := exec.Command(fake)
	cmd.Env = append(os.Environ(), "FAKE_SERVE_DIR="+throwaway, "FAKE_SERVE_URL="+srv.URL, "FAKE_SERVE_VERSION=v")
	// Detached like Start (Setsid/process-group) so test death cannot orphan
	// confusingly; parent keeps handle to kill at the end.
	detach(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleeper: %v", err)
	}
	sleeperPID := cmd.Process.Pid
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()
	// Wait for the sleeper to write its throwaway registration (liveness).
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(throwaway, "server.json")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sleeper never wrote throwaway registration")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !isRunning(sleeperPID) {
		t.Fatalf("sleeper pid %d should be running", sleeperPID)
	}
	// Live file holds the sleeper PID with id1; stale info carries a
	// different id. StopProcess must NOT signal the live PID (PID-reuse
	// safety: re-reads healthy() and compares SameRegistration).
	id1 := "owner-live"
	id2 := "owner-stale"
	ver := "guard-1.0.0"
	live := Registration{URL: srv.URL, PID: sleeperPID}
	live.ID = &id1
	live.Version = &ver
	if err := WriteRegistration(dir, live); err != nil {
		t.Fatal(err)
	}
	stale := Registration{URL: srv.URL, PID: sleeperPID}
	stale.ID = &id2
	stale.Version = &ver
	if err := StopProcess(dir, stale); err != nil {
		t.Fatalf("mismatched StopProcess should be a no-op nil, got %v", err)
	}
	if !isRunning(sleeperPID) {
		t.Fatalf("PID-reuse guard failed: live pid %d was signaled for stale id", sleeperPID)
	}
	back, err := ReadRegistration(dir)
	if err != nil {
		t.Fatalf("guard must not remove file: %v", err)
	}
	if back.ID == nil || *back.ID != id1 {
		t.Fatalf("guard must leave live registration, got %+v", back)
	}
}
