// Package update is the logic of 'planus update': it finds the newest
// release, runs its install script and refreshes what Planus installed.
package update

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// repository is the GitHub repository that has the releases.
	repository = "johnvilela/planus"
	// timeout is the longest time a request to GitHub can take.
	timeout = 30 * time.Second
)

// parseVersion reads a version such as v0.10.0 or 0.10.0. Text after a
// dash, such as the commit of a build between two releases, does not count.
func parseVersion(text string) ([3]int, error) {
	var numbers [3]int
	core, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(text), "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != len(numbers) {
		return numbers, fmt.Errorf("invalid version %q", text)
	}
	for i, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return numbers, fmt.Errorf("invalid version %q", text)
		}
		numbers[i] = number
	}
	return numbers, nil
}

// newer reports whether the version latest is after the version current.
func newer(current, latest string) (bool, error) {
	have, err := parseVersion(current)
	if err != nil {
		return false, err
	}
	found, err := parseVersion(latest)
	if err != nil {
		return false, err
	}
	for i := range have {
		if found[i] != have[i] {
			return found[i] > have[i], nil
		}
	}
	return false, nil
}

// source tells where the newest release and its install script are. The
// PLANUS_UPDATE_SOURCE environment variable gives another place, for tests.
func source() (latest string, script func(tag string) string) {
	if base := strings.TrimRight(os.Getenv("PLANUS_UPDATE_SOURCE"), "/"); base != "" {
		return base + "/latest", func(tag string) string { return base + "/" + tag + "/install.sh" }
	}
	return "https://api.github.com/repos/" + repository + "/releases/latest", func(tag string) string {
		return "https://raw.githubusercontent.com/" + repository + "/" + tag + "/install.sh"
	}
}

// errNoRelease means GitHub has no release, or the repository is not public.
var errNoRelease = errors.New("no release found for " + repository)

// fetch reads a URL of GitHub.
func fetch(url string) ([]byte, error) {
	response, err := (&http.Client{Timeout: timeout}).Get(url)
	if err != nil {
		return nil, fmt.Errorf("cannot reach GitHub: %w", err)
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusNotFound:
		return nil, errNoRelease
	case response.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("GitHub answered %s", response.Status)
	}
	return io.ReadAll(io.LimitReader(response.Body, 1<<20))
}

// Update compares the version current with the newest release. When the
// release is newer, it runs the install script of that release for the
// folder of binary, the path of the planus that runs. With check it only
// tells what it found. The script writes to stdout and stderr.
func Update(current, binary string, check bool, stdout, stderr io.Writer) error {
	if _, err := parseVersion(current); err != nil {
		return fmt.Errorf("this build has no version (%s), so Planus cannot compare it. Install a release: see the README", current)
	}
	latestURL, scriptURL := source()
	body, err := fetch(latestURL)
	if err != nil {
		return err
	}
	var release struct {
		Tag string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return fmt.Errorf("read the answer of GitHub: %w", err)
	}
	latest := release.Tag
	available, err := newer(current, latest)
	if err != nil {
		return err
	}
	if !available {
		fmt.Fprintf(stdout, "✓ Planus %s is up to date\n", current)
		return nil
	}
	fmt.Fprintf(stdout, "Planus %s is available. You have %s.\n", latest, current)
	if check {
		fmt.Fprintln(stdout, "Run 'planus update' to install it.")
		return nil
	}
	script, err := fetch(scriptURL(latest))
	if err != nil {
		return fmt.Errorf("get the install script: %w", err)
	}
	binary, err = filepath.EvalSymlinks(binary)
	if err != nil {
		return fmt.Errorf("find the planus binary: %w", err)
	}
	// The script copies the database, applies the migrations with the new
	// binary and then puts that binary in the place of this one. Then it
	// runs 'update --refresh' of the new binary: this process is the old
	// version, with the old skills.
	command := exec.Command("sh", "-s")
	command.Stdin, command.Stdout, command.Stderr = bytes.NewReader(script), stdout, stderr
	command.Env = append(os.Environ(), "PLANUS_VERSION="+latest, "PLANUS_INSTALL_DIR="+filepath.Dir(binary))
	if err := command.Run(); err != nil {
		return fmt.Errorf("the install script failed: %w", err)
	}
	return nil
}

// Refresh makes what Planus installed use this version. migrate applies
// the database migrations, with a copy of the database first; skills
// writes the skills of the agents again. A step that fails does not stop
// the next one.
func Refresh(stdout io.Writer, migrate, skills func() error) error {
	err := errors.Join(migrate(), skills())
	fmt.Fprintln(stdout, "Start a new session of your AI agents: open sessions keep the old skills and tools.")
	return err
}
