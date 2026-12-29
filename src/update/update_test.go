package update

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, test := range []struct {
		current, latest string
		want            bool
	}{
		{"v0.10.0", "v0.10.1", true},
		{"v0.9.9", "v0.10.0", true},
		{"0.9.0", "v1.0.0", true},
		{"v0.10.0", "v0.10.0", false},
		{"v0.10.0", "v0.9.0", false},
		{"v0.10.0-3-gabc-dirty", " v0.10.0\n", false},
	} {
		if got, err := newer(test.current, test.latest); err != nil || got != test.want {
			t.Errorf("newer(%q, %q) = %v, %v, want %v", test.current, test.latest, got, err, test.want)
		}
	}
	for _, bad := range []string{"dev", "v1.2", "v1.x.0", "v1.-2.0"} {
		if _, err := newer("v1.0.0", bad); err == nil {
			t.Errorf("newer accepted the latest version %q", bad)
		}
		if _, err := newer(bad, "v1.0.0"); err == nil {
			t.Errorf("newer accepted the current version %q", bad)
		}
	}
}

func TestSource(t *testing.T) {
	t.Setenv("PLANUS_UPDATE_SOURCE", "")
	latest, script := source()
	if latest != "https://api.github.com/repos/johnvilela/planus/releases/latest" || script("v0.2.0") != "https://raw.githubusercontent.com/johnvilela/planus/v0.2.0/install.sh" {
		t.Fatalf("source = %q, %q", latest, script("v0.2.0"))
	}
}

// releases is a fake of GitHub: it has the newest release and its
// install script, which writes what it got to the file log.
func releases(t *testing.T, latest, log string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			if r.Header.Get("User-Agent") == "" {
				t.Error("request without a User-Agent")
			}
			w.Write([]byte(`{"tag_name": "` + latest + `", "name": "Release"}`))
		case "/v0.3.0/install.sh":
			w.Write([]byte("echo \"version=$PLANUS_VERSION dir=$PLANUS_INSTALL_DIR\" > '" + log + "'\necho installed by the script\necho a warning >&2\n"))
		case "/v0.4.0/install.sh":
			w.Write([]byte("exit 3\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("PLANUS_UPDATE_SOURCE", server.URL+"/")
}

func TestUpdate(t *testing.T) {
	folder := t.TempDir()
	log := filepath.Join(folder, "script.log")
	binary := filepath.Join(folder, "bin", "planus")
	if err := os.Mkdir(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	// The binary in the PATH can be a link: the install goes to the real folder.
	link := filepath.Join(folder, "planus")
	if err := os.Symlink(binary, link); err != nil {
		t.Fatal(err)
	}
	run := func(latest, current, binary string, check bool) (stdout, stderr string, err error) {
		t.Helper()
		releases(t, latest, log)
		var out, errs bytes.Buffer
		err = Update(current, binary, check, &out, &errs)
		return out.String(), errs.String(), err
	}

	for _, latest := range []string{"v0.2.0", "v0.1.0"} {
		for _, check := range []bool{false, true} {
			if stdout, _, err := run(latest, "v0.2.0", link, check); err != nil || stdout != "✓ Planus v0.2.0 is up to date\n" {
				t.Fatalf("update with %s: %q, %v", latest, stdout, err)
			}
		}
	}
	// A check tells and changes nothing.
	want := "Planus v0.3.0 is available. You have v0.2.0.\nRun 'planus update' to install it.\n"
	if stdout, _, err := run("v0.3.0", "v0.2.0", link, true); err != nil || stdout != want {
		t.Fatalf("check: %q, %v", stdout, err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("the install script ran without an update")
	}

	// A newer release runs its install script, for that version and in
	// the folder of this binary.
	stdout, stderr, err := run("v0.3.0", "v0.2.0", link, false)
	if err != nil || stdout != "Planus v0.3.0 is available. You have v0.2.0.\ninstalled by the script\n" || stderr != "a warning\n" {
		t.Fatalf("update: %q, %q, %v", stdout, stderr, err)
	}
	if got, _ := os.ReadFile(log); string(got) != "version=v0.3.0 dir="+filepath.Dir(binary)+"\n" {
		t.Fatalf("the script got %q", got)
	}

	for _, test := range []struct{ name, latest, current, binary, want string }{
		{"a build without a version", "v0.3.0", "dev", link, "has no version (dev)"},
		{"a release with a bad tag", "nightly", "v0.2.0", link, `invalid version "nightly"`},
		{"a release without its script", "v0.5.0", "v0.2.0", link, "get the install script: no release found"},
		{"a binary that is gone", "v0.3.0", "v0.2.0", filepath.Join(folder, "none"), "find the planus binary"},
		{"a script that fails", "v0.4.0", "v0.2.0", link, "the install script failed: exit status 3"},
	} {
		if _, _, err := run(test.latest, test.current, test.binary, false); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: error %v, want %q", test.name, err, test.want)
		}
	}
}

func TestUpdateWithBadAnswers(t *testing.T) {
	answer := func(handler http.HandlerFunc) error {
		t.Helper()
		server := httptest.NewServer(handler)
		defer server.Close()
		t.Setenv("PLANUS_UPDATE_SOURCE", server.URL)
		return Update("v0.2.0", "", true, &bytes.Buffer{}, &bytes.Buffer{})
	}
	if err := answer(http.NotFound); !errors.Is(err, errNoRelease) {
		t.Errorf("no release: %v", err)
	}
	if err := answer(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }); err == nil || !strings.Contains(err.Error(), "GitHub answered 403") {
		t.Errorf("an error of GitHub: %v", err)
	}
	if err := answer(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }); err == nil || !strings.Contains(err.Error(), "read the answer of GitHub") {
		t.Errorf("an answer that is not JSON: %v", err)
	}
	// The answer stops before its end.
	cut := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.Write([]byte("{"))
	}
	if err := answer(cut); err == nil || !strings.Contains(err.Error(), "EOF") {
		t.Errorf("a cut answer: %v", err)
	}
	t.Setenv("PLANUS_UPDATE_SOURCE", "http://127.0.0.1:1")
	if err := Update("v0.2.0", "", true, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "cannot reach GitHub") {
		t.Errorf("no network: %v", err)
	}
}

func TestRefresh(t *testing.T) {
	hint := "Start a new session of your AI agents: open sessions keep the old skills and tools.\n"
	var out bytes.Buffer
	var steps []string
	step := func(name string, err error) func() error {
		return func() error {
			steps = append(steps, name)
			return err
		}
	}
	if err := Refresh(&out, step("database", nil), step("skills", nil)); err != nil || out.String() != hint || strings.Join(steps, " ") != "database skills" {
		t.Fatalf("refresh: %q, %v, steps %v", out.String(), err, steps)
	}
	// A step that fails does not stop the next one.
	out.Reset()
	steps = nil
	databaseErr, skillsErr := errors.New("no database"), errors.New("no skills")
	err := Refresh(&out, step("database", databaseErr), step("skills", skillsErr))
	if !errors.Is(err, databaseErr) || !errors.Is(err, skillsErr) || out.String() != hint || len(steps) != 2 {
		t.Fatalf("refresh with errors: %q, %v, steps %v", out.String(), err, steps)
	}
}
