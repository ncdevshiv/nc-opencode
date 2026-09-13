// Package daemon mirrors packages/cli/src/services/daemon.ts.
//
// TS core remains authoritative for server behavior. This package is a
// byte-identical port of the launcher-side mechanics only:
//   - Registration {id, version, url, pid} JSON shape
//   - server.json + password file 0600 atomic tmp+rename writes
//   - healthy via GET {url}/api/health with 2s timeout (v2.health.get)
//   - compatible version check against the expected installation version
//   - stopProcess SIGTERM -> poll 50ms x100 -> SIGKILL with PID-reuse safety
//   - start spawns "<execPath> [entrypoint] serve --register" detached
//   - register writes JSON + heartbeat + finalizer (unregister-if-owned)
package daemon

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Registration mirrors the TS Schema.Struct in daemon.ts.
// ID and Version are optional in TS; URL is required; PID must be > 0.
type Registration struct {
	ID      *string `json:"id,omitempty"`
	Version *string `json:"version,omitempty"`
	URL     string  `json:"url"`
	PID     int     `json:"pid"`
}

// Validate reports whether r satisfies the TS schema constraints.
func (r Registration) Validate() error {
	if r.URL == "" {
		return fmt.Errorf("registration url is required")
	}
	if r.PID <= 0 {
		return fmt.Errorf("registration pid must be > 0")
	}
	return nil
}

// SameRegistration mirrors sameRegistration in daemon.ts.
func SameRegistration(a, b Registration) bool {
	return strPtrEq(a.ID, b.ID) && strPtrEq(a.Version, b.Version) && a.URL == b.URL && a.PID == b.PID
}

func strPtrEq(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// ServerFile returns <dir>/server.json.
func ServerFile(dir string) string { return filepath.Join(dir, "server.json") }

// PasswordFile returns <dir>/password.
func PasswordFile(dir string) string { return filepath.Join(dir, "password") }

// ReadRegistration reads and decodes server.json.
func ReadRegistration(dir string) (Registration, error) {
	data, err := os.ReadFile(ServerFile(dir))
	if err != nil {
		return Registration{}, err
	}
	var r Registration
	if err := json.Unmarshal(data, &r); err != nil {
		return Registration{}, err
	}
	if err := r.Validate(); err != nil {
		return Registration{}, err
	}
	return r, nil
}

// writeAtomic writes data to tmp then renames to dst, creating dir.
// Mode 0600 mirrors { mode: 0o600 } in daemon.ts (best-effort on Windows).
func writeAtomic(dir, dst, tmp string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// WriteRegistration writes reg atomically. Temp name mirrors TS register:
// <file>.<id>.tmp when ID is present, else <file>.tmp.
func WriteRegistration(dir string, reg Registration) error {
	if err := reg.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(reg)
	if err != nil {
		return err
	}
	file := ServerFile(dir)
	tmp := file + ".tmp"
	if reg.ID != nil && *reg.ID != "" {
		tmp = file + "." + *reg.ID + ".tmp"
	}
	return writeAtomic(dir, file, tmp, data)
}

// RemoveRegistration removes server.json, ignoring missing files.
// Mirrors fs.remove(file).pipe(Effect.ignore).
func RemoveRegistration(dir string) {
	_ = os.Remove(ServerFile(dir))
}

// Password mirrors the TS password() effect.
//
// If an explicit value is given it is stored. Otherwise the existing file
// is reused when non-empty. A fresh credential is 32 random bytes encoded
// as base64url (crypto.randomBytes(32).toString("base64url")).
func Password(dir string, value ...string) (string, error) {
	file := PasswordFile(dir)
	if len(value) == 0 {
		if data, err := os.ReadFile(file); err == nil && len(data) > 0 {
			return string(data), nil
		}
		generated, err := randomBase64URL(32)
		if err != nil {
			return "", err
		}
		if err := writeAtomic(dir, file, file+".tmp", []byte(generated)); err != nil {
			return "", err
		}
		return generated, nil
	}
	generated := value[0]
	if err := writeAtomic(dir, file, file+".tmp", []byte(generated)); err != nil {
		return "", err
	}
	return generated, nil
}

func randomBase64URL(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// NewID generates a UUIDv4 string like crypto.randomUUID() in TS.
func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// AuthHeader builds the Basic header like ServerAuth.headers().
// Mirrors ServerAuth.header in packages/server/src/auth.ts: a falsy password
// yields no header (TS returns undefined). Callers send no Authorization
// header when this returns "". Healthy always passes the stored Password
// (never empty), so the empty case only triggers for explicit "" callers.
func AuthHeader(password string) string {
	if password == "" {
		return ""
	}
	user := os.Getenv("OPENCODE_SERVER_USERNAME")
	if user == "" {
		user = "opencode"
	}
	creds := user + ":" + password
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(creds))
}

// HealthTimeout mirrors AbortSignal.timeout(2_000).
const HealthTimeout = 2 * time.Second

// Healthy mirrors the TS healthy() effect: read registration, GET
// {url}/api/health with a 2s timeout and auth headers, require
// {healthy:true}. Returns the registration on success.
func Healthy(dir string) (Registration, error) {
	info, err := ReadRegistration(dir)
	if err != nil {
		return Registration{}, err
	}
	password, err := Password(dir)
	if err != nil {
		return Registration{}, err
	}
	url := strings.TrimSuffix(info.URL, "/") + "/api/health"
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return Registration{}, err
	}
	if h := AuthHeader(password); h != "" {
		req.Header.Set("Authorization", h)
	}
	client := &http.Client{Timeout: HealthTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return Registration{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Registration{}, fmt.Errorf("Registered server is not healthy: status %d", resp.StatusCode)
	}
	var body struct {
		Healthy *bool `json:"healthy"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return Registration{}, fmt.Errorf("Registered server is not healthy: %w", err)
	}
	if body.Healthy == nil || *body.Healthy != true {
		return Registration{}, fmt.Errorf("Registered server is not healthy")
	}
	return info, nil
}

// Compatible mirrors compatible(): healthy + version equality.
func Compatible(dir, expectedVersion string) (Registration, error) {
	info, err := Healthy(dir)
	if err != nil {
		return Registration{}, err
	}
	got := ""
	if info.Version != nil {
		got = *info.Version
	}
	if got != expectedVersion {
		return Registration{}, fmt.Errorf("Registered server version does not match the client")
	}
	return info, nil
}

// healthyOption returns (info, true, nil) on success, ("", false, nil) when
// the server is not healthy. Mirrors Effect.option around healthy().
func healthyOption(dir string) (Registration, bool) {
	info, err := Healthy(dir)
	if err != nil {
		return Registration{}, false
	}
	return info, true
}

// awaitStopped mirrors awaitStopped(): signal 0 probe; returns true when the
// PID is gone, error when still running.
func awaitStopped(pid int) error {
	if pid <= 0 {
		return nil
	}
	if !isRunning(pid) {
		return nil
	}
	return fmt.Errorf("Server process %d is still running", pid)
}

// StopPollInterval mirrors Schedule.spaced("50 millis").
const StopPollInterval = 50 * time.Millisecond

// StopPollAttempts mirrors Schedule.recurs(100).
const StopPollAttempts = 100

func pollStopped(pid int) bool {
	for i := 0; i < StopPollAttempts; i++ {
		if awaitStopped(pid) == nil {
			return true
		}
		time.Sleep(StopPollInterval)
	}
	return awaitStopped(pid) == nil
}

// StopProcess mirrors stopProcess() including PID-reuse safety: it re-reads
// healthy() before signaling and again before escalating to SIGKILL. A
// stale registration that no longer matches the live server is never
// signaled.
func StopProcess(dir string, info Registration) error {
	current, ok := healthyOption(dir)
	if !ok || !SameRegistration(current, info) {
		return nil
	}
	signalPID(info.PID, syscall.SIGTERM)
	if pollStopped(info.PID) {
		return nil
	}
	latest, ok := healthyOption(dir)
	if !ok || !SameRegistration(latest, info) {
		return nil
	}
	signalPID(info.PID, syscall.SIGKILL)
	// Final wait mirrors the second awaitStopped retry; failure propagates.
	for i := 0; i < StopPollAttempts; i++ {
		if awaitStopped(info.PID) == nil {
			return nil
		}
		time.Sleep(StopPollInterval)
	}
	return awaitStopped(info.PID)
}

// IsCompiled mirrors path.basename(process.execPath).replace(/\.exe$/,"") !== "bun".
func IsCompiled(execPath string) bool {
	base := filepath.Base(execPath)
	base = strings.TrimSuffix(base, ".exe")
	return base != "bun"
}

// Start mirrors start(): reuse a compatible live server, else stop the stale
// one, spawn "<execPath> [entrypoint] serve --register" detached, then poll
// compatible() 50ms x100. Returns the server URL or "Failed to start server".
func Start(dir, execPath, entrypoint, expectedVersion string) (string, error) {
	if existing, ok := healthyOption(dir); ok {
		got := ""
		if existing.Version != nil {
			got = *existing.Version
		}
		if got == expectedVersion && IsCompiled(execPath) {
			return existing.URL, nil
		}
		_ = StopProcess(dir, existing)
	}
	compiled := IsCompiled(execPath)
	if !compiled && entrypoint == "" {
		return "", fmt.Errorf("Failed to resolve CLI entrypoint")
	}
	args := []string{"serve", "--register"}
	if !compiled {
		args = append([]string{entrypoint}, args...)
	}
	cmd := exec.Command(execPath, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("Failed to start server: %w", err)
	}
	_ = cmd.Process.Release()
	if info, ok := pollCompatible(dir, expectedVersion); ok {
		return info.URL, nil
	}
	return "", fmt.Errorf("Failed to start server")
}

// pollCompatible mirrors the start() retry: compatible() 50ms x100.
func pollCompatible(dir, expectedVersion string) (Registration, bool) {
	for i := 0; i < StopPollAttempts; i++ {
		if info, err := Compatible(dir, expectedVersion); err == nil {
			return info, true
		}
		time.Sleep(StopPollInterval)
	}
	if info, err := Compatible(dir, expectedVersion); err == nil {
		return info, true
	}
	return Registration{}, false
}

// StartWithServeBin mirrors start() for the lildax-go CLI path.
//
// It reuses a compatible live server (healthy + version match) when serveBin
// is compiled, else stops the stale one via StopProcess (PID-reuse safe:
// StopProcess re-reads healthy() before SIGTERM and again before SIGKILL, so
// a stale registration that no longer matches the live server is never
// signaled), spawns "<serveBin> serve --register [extraServeArgs...]"
// detached (Setsid on POSIX, DETACHED_PROCESS+NEW_PROCESS_GROUP on Windows),
// then polls Compatible 50ms x100. Returns the server URL or
// "Failed to start server".
//
// serveBin resolution lives in the caller (cmd): --serve-bin flag, else
// OPENCODE_SERVE_BIN, else launcher.ResolveTarget(walkRoot). A bun
// serveBin (IsCompiled false) fails with "Failed to resolve CLI entrypoint",
// mirroring TS start() requiring an entrypoint for uncompiled execPath; the
// Go path has no entrypoint concept.
func StartWithServeBin(dir, serveBin string, extraServeArgs []string, expectedVersion string) (string, error) {
	// Fail fast before touching a live server: unlike TS start() (bun +
	// entrypoint can still respawn), the Go path has no entrypoint concept
	// so a bun serveBin can never spawn — stopping first would destroy a
	// healthy compatible server then fail.
	if !IsCompiled(serveBin) {
		return "", fmt.Errorf("Failed to resolve CLI entrypoint")
	}
	if existing, ok := healthyOption(dir); ok {
		got := ""
		if existing.Version != nil {
			got = *existing.Version
		}
		if got == expectedVersion {
			return existing.URL, nil
		}
		_ = StopProcess(dir, existing)
	}
	args := []string{"serve", "--register"}
	args = append(args, extraServeArgs...)
	cmd := exec.Command(serveBin, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("Failed to start server: %w", err)
	}
	_ = cmd.Process.Release()
	if info, ok := pollCompatible(dir, expectedVersion); ok {
		return info.URL, nil
	}
	return "", fmt.Errorf("Failed to start server")
}

// Status mirrors status(): healthy + version match returns the URL; a live
// but mismatched server returns ("", false); a dead registration is removed
// and returns ("", false).
func Status(dir, expectedVersion string) (string, bool) {
	existing, ok := healthyOption(dir)
	if !ok {
		RemoveRegistration(dir)
		return "", false
	}
	got := ""
	if existing.Version != nil {
		got = *existing.Version
	}
	if got == expectedVersion {
		return existing.URL, true
	}
	return "", false
}

// Stop mirrors stop(): only signals after authenticating the live server
// (PID-reuse safety), then removes server.json.
func Stop(dir string) {
	existing, ok := healthyOption(dir)
	if !ok {
		RemoveRegistration(dir)
		return
	}
	_ = StopProcess(dir, existing)
	RemoveRegistration(dir)
}

// Register mirrors register(address): writes {id, version, url, pid}
// atomically with 0600 and returns the owner id. Callers own two follow-ups
// that TS runs inside an Effect Scope:
//   - Heartbeat: poll every 10s, SIGTERM self when the file no longer holds id.
//   - UnregisterIfOwned: finalizer removing the file only when id matches.
func Register(dir, url, version string, pid int) (string, error) {
	id, err := NewID()
	if err != nil {
		return "", err
	}
	reg := Registration{URL: url, PID: pid}
	reg.ID = &id
	reg.Version = &version
	if err := WriteRegistration(dir, reg); err != nil {
		return "", err
	}
	return id, nil
}

// ShouldSelfTerminate reports whether the heartbeat should SIGTERM self:
// true when the registration is missing/unreadable or holds a different id.
// Mirrors the heartbeat body in register().
func ShouldSelfTerminate(dir, ownerID string) bool {
	info, err := ReadRegistration(dir)
	if err != nil {
		return true
	}
	if info.ID == nil || *info.ID != ownerID {
		return true
	}
	return false
}

// UnregisterIfOwned mirrors the register() finalizer: remove server.json
// only when its id matches ownerID.
func UnregisterIfOwned(dir, ownerID string) {
	info, err := ReadRegistration(dir)
	if err != nil {
		return
	}
	if info.ID != nil && *info.ID == ownerID {
		RemoveRegistration(dir)
	}
}

// HeartbeatInterval mirrors Schedule.spaced("10 seconds") in register().
const HeartbeatInterval = 10 * time.Second
