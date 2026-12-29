package update

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The tests of install.sh run the real script against a fake release.
// The asset is a shell script that writes its arguments to the file log.
// With FAKE_INIT_FAILS its init breaks the database and fails.
func TestInstallScript(t *testing.T) {
	script, err := filepath.Abs("../../install.sh")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "planus.log")
	asset := []byte("#!/bin/sh\nif [ \"$1\" = version ]; then echo 'planus v0.3.0'; exit 0; fi\necho \"$@\" >> '" + log + "'\n" +
		"if [ -n \"$FAKE_INIT_FAILS\" ]; then echo broken > \"$PLANUS_DB\"; echo 'migration failed' >&2; exit 1; fi\n" +
		"if [ \"$1\" = update ] && [ -n \"$FAKE_REFRESH_FAILS\" ]; then echo 'refresh failed' >&2; exit 1; fi\n")
	sum := sha256.Sum256(asset)
	checksum := hex.EncodeToString(sum[:])
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		if strings.Contains(r.URL.Path, "v9.9.9") { // not a release
			http.NotFound(w, r)
			return
		}
		switch filepath.Base(r.URL.Path) {
		case "planus-linux-amd64":
			w.Write(asset)
		case "checksums.txt":
			w.Write([]byte(checksum + "  planus-linux-amd64\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	const path = "/usr/bin:/bin"
	// install runs the script in a home folder. Later values of env win.
	install := func(home string, env ...string) (output string, status int) {
		t.Helper()
		requests = nil
		os.Remove(log)
		command := exec.Command("sh", script)
		command.Env = append([]string{"PATH=" + path, "HOME=" + home, "PLANUS_RELEASES_URL=" + server.URL}, env...)
		out, err := command.CombinedOutput()
		if exit, ok := err.(*exec.ExitError); ok {
			status = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("run install.sh: %v", err)
		}
		return string(out), status
	}
	ran := func() string {
		got, _ := os.ReadFile(log)
		return string(got)
	}
	names := func(folder string) string {
		files, _ := os.ReadDir(folder)
		var found []string
		for _, file := range files {
			found = append(found, file.Name())
		}
		return strings.Join(found, " ")
	}

	// A new install takes the newest release and uses the default folders.
	home := t.TempDir()
	target := filepath.Join(home, ".local", "bin")
	output, status := install(home)
	if status != 0 || !strings.Contains(output, "✓ planus v0.3.0 installed in "+target+"\n") {
		t.Fatalf("install: status %d\n%s", status, output)
	}
	if info, err := os.Stat(filepath.Join(target, "planus")); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("installed binary: %v, %v", info, err)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "planus")); string(got) != string(asset) {
		t.Fatal("the installed binary is not the asset of the release")
	}
	if got := strings.Join(requests, " "); got != "/latest/download/planus-linux-amd64 /latest/download/checksums.txt" {
		t.Fatalf("requests = %q", got)
	}
	// The new binary sets up the database, then refreshes the skills.
	if ran() != "init\nupdate --refresh\n" {
		t.Fatalf("the new binary ran %q, want init and update --refresh", ran())
	}
	if !strings.Contains(output, target+" is not in your PATH") || !strings.Contains(output, "export PATH=\""+target+":$PATH\"") {
		t.Errorf("no advice about the PATH:\n%s", output)
	}
	if strings.Contains(output, "Copy of the database") || names(target) != "planus" || names(home) != ".local" {
		t.Errorf("a new install left %q in the folder of the binary and %q in the home:\n%s", names(target), names(home), output)
	}

	// With a version it takes that release, in the folder that was given.
	// It replaces the binary that is there. A refresh that fails does not
	// fail the install.
	target = filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "planus"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	output, status = install(t.TempDir(), "PLANUS_INSTALL_DIR="+target, "PLANUS_VERSION=v0.3.0", "PATH="+target+":"+path, "FAKE_REFRESH_FAILS=1")
	if status != 0 || strings.Contains(output, "is not in your PATH") || !strings.Contains(output, "refresh failed") || !strings.Contains(output, "Run 'planus update --refresh'") {
		t.Fatalf("install of a version: status %d\n%s", status, output)
	}
	if got := strings.Join(requests, " "); got != "/download/v0.3.0/planus-linux-amd64 /download/v0.3.0/checksums.txt" {
		t.Fatalf("requests = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "planus")); string(got) != string(asset) || names(target) != "planus" {
		t.Fatalf("the binary was not replaced, or files stayed: %q", names(target))
	}

	// An update keeps a copy of the database before the migrations run.
	database := filepath.Join(t.TempDir(), "data", "planus.db")
	if err := os.Mkdir(filepath.Dir(database), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(database, []byte("my tasks"), 0o600); err != nil {
		t.Fatal(err)
	}
	copies := func() []string {
		found, _ := filepath.Glob(database + ".backup-*")
		return found
	}
	output, status = install(t.TempDir(), "PLANUS_INSTALL_DIR="+target, "PLANUS_DB="+database)
	backups := copies()
	if status != 0 || len(backups) != 1 || !strings.Contains(output, "Copy of the database: "+backups[0]+"\n") {
		t.Fatalf("update with a database: status %d, copies %v\n%s", status, backups, output)
	}
	if got, _ := os.ReadFile(backups[0]); string(got) != "my tasks" {
		t.Fatalf("copy of the database = %q", got)
	}
	if info, _ := os.Stat(backups[0]); info.Mode().Perm() != 0o600 {
		t.Errorf("copy of the database has the mode %v", info.Mode().Perm())
	}
	if got, _ := os.ReadFile(database); string(got) != "my tasks" {
		t.Fatalf("database after the update = %q", got)
	}
	// The default database is ~/.planus/planus.db.
	home = t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".planus"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".planus", "planus.db"), []byte("my tasks"), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, status = install(home, "PLANUS_INSTALL_DIR="+target); status != 0 || !strings.Contains(output, "Copy of the database: "+filepath.Join(home, ".planus", "planus.db.backup-")) {
		t.Fatalf("update with the default database: status %d\n%s", status, output)
	}

	// When the migrations fail, the database comes back and the binary
	// that was there stays.
	if err := os.WriteFile(filepath.Join(target, "planus"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	output, status = install(t.TempDir(), "PLANUS_INSTALL_DIR="+target, "PLANUS_DB="+database, "FAKE_INIT_FAILS=1")
	if status == 0 || !strings.Contains(output, "migration failed") || !strings.Contains(output, "The database is as it was") || strings.Contains(output, "installed in") {
		t.Fatalf("update with a failed init: status %d\n%s", status, output)
	}
	if got, _ := os.ReadFile(database); string(got) != "my tasks" {
		t.Fatalf("database after a failed init = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(target, "planus")); string(got) != "old" || names(target) != "planus" || ran() != "init\n" {
		t.Fatalf("a failed init changed the folder of the binary (%q) or ran more than init (%q)", names(target), ran())
	}
	// A new install with a failed init installs nothing.
	empty := filepath.Join(t.TempDir(), "bin")
	fresh := filepath.Join(t.TempDir(), "planus.db")
	output, status = install(t.TempDir(), "PLANUS_INSTALL_DIR="+empty, "PLANUS_DB="+fresh, "FAKE_INIT_FAILS=1")
	if status == 0 || !strings.Contains(output, "could not create the database: nothing was installed") || names(empty) != "" {
		t.Fatalf("install with a failed init: status %d, files %q\n%s", status, names(empty), output)
	}

	// A file with a wrong checksum is not installed and does not run.
	checksum = strings.Repeat("0", 64)
	before := len(copies())
	output, status = install(t.TempDir(), "PLANUS_INSTALL_DIR="+empty, "PLANUS_DB="+database)
	if status == 0 || !strings.Contains(output, "the checksum of planus-linux-amd64 is wrong: nothing was installed") {
		t.Fatalf("install with a bad checksum: status %d\n%s", status, output)
	}
	if names(empty) != "" || ran() != "" || len(copies()) != before {
		t.Fatalf("a bad download left files %q, ran %q or copied the database: %v", names(empty), ran(), copies())
	}
	// A release that does not exist is an error.
	if output, status = install(t.TempDir(), "PLANUS_INSTALL_DIR="+empty, "PLANUS_VERSION=v9.9.9"); status == 0 || !strings.Contains(output, "cannot download") || names(empty) != "" {
		t.Fatalf("install without a release: status %d\n%s", status, output)
	}
	// Only the systems that have a release can install.
	output, status = install(t.TempDir(), "PLANUS_INSTALL_DIR="+empty, "PLANUS_SYSTEM=Darwin arm64")
	if status == 0 || !strings.Contains(output, "no planus release for Darwin arm64") || len(requests) != 0 || names(empty) != "" {
		t.Fatalf("install on another system: status %d, requests %v\n%s", status, requests, output)
	}
}
