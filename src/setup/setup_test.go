package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

var skillFiles = fstest.MapFS{
	"README.md":                  {Data: []byte("not a skill")},
	"planus-today/SKILL.md":      {Data: []byte("today")},
	"planus-today/refs/dates.md": {Data: []byte("dates")},
	"planus-review/SKILL.md":     {Data: []byte("review")},
}

// fakeHome makes an empty home folder and points every folder an agent
// could write to at a fake one.
func fakeHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("PATH", t.TempDir())
	return home
}

// fakeProgram puts a program in the fake PATH that logs its arguments and
// then runs the given shell lines. It returns the log file.
func fakeProgram(t *testing.T, name, body string) string {
	t.Helper()
	log := filepath.Join(t.TempDir(), "log")
	script := "#!/bin/sh\necho \"" + name + " $*\" >> '" + log + "'\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return log
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantError(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("error = %v, want it to contain %q", err, part)
	}
}

func TestAgents(t *testing.T) {
	var got []string
	for _, agent := range Agents {
		got = append(got, agent.Key+"="+agent.Name)
	}
	if want := "claude=Claude Code codex=Codex opencode=opencode gemini=Gemini CLI antigravity=Antigravity"; strings.Join(got, " ") != want {
		t.Fatalf("Agents = %v, want %s", got, want)
	}
	if got, want := Usage(), "give an agent: claude, codex, opencode, gemini or antigravity"; got != want {
		t.Fatalf("Usage = %q, want %q", got, want)
	}
}

func TestSetupClaude(t *testing.T) {
	home := fakeHome(t)
	// remove fails as the real program does when the server is absent.
	log := fakeProgram(t, "claude", `case "$*" in *remove*) echo absent; exit 1;; esac`)
	dir := filepath.Join(home, ".claude", "skills")
	put(t, filepath.Join(dir, "planus-today", "old.md"), "old")
	put(t, filepath.Join(dir, "other", "SKILL.md"), "other")

	lines, err := Setup("claude", "/opt/planus", home, skillFiles)
	if err != nil {
		t.Fatal(err)
	}
	want := "claude mcp remove --scope user planus\nclaude mcp add --scope user planus -- /opt/planus mcp\n"
	if got := read(t, log); got != want {
		t.Fatalf("commands:\n%s\nwant:\n%s", got, want)
	}
	for path, content := range map[string]string{
		"planus-today/SKILL.md": "today", "planus-today/refs/dates.md": "dates",
		"planus-review/SKILL.md": "review", "other/SKILL.md": "other",
	} {
		if got := read(t, filepath.Join(dir, path)); got != content {
			t.Fatalf("%s = %q, want %q", path, got, content)
		}
	}
	for _, gone := range []string{"planus-today/old.md", "README.md"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s must not exist: %v", gone, err)
		}
	}
	text := strings.Join(lines, "\n")
	for _, part := range []string{"Claude Code", "/opt/planus mcp", dir, "planus-review, planus-today", "new session"} {
		if !strings.Contains(text, part) {
			t.Fatalf("lines %q do not contain %q", text, part)
		}
	}
}

// Gemini CLI reads ~/.agents/skills. Antigravity runs as agy, and its
// app, CLI and IDE share ~/.gemini/config.
func TestSetupGeminiAndAntigravity(t *testing.T) {
	for agent, want := range map[string][3]string{
		"gemini":      {"gemini", "gemini mcp add --scope user planus /opt/planus mcp\n", filepath.Join(".agents", "skills")},
		"antigravity": {"agy", "agy mcp add planus /opt/planus mcp\n", filepath.Join(".gemini", "config", "skills")},
	} {
		t.Run(agent, func(t *testing.T) {
			home := fakeHome(t)
			log := fakeProgram(t, want[0], "")
			lines, err := Setup(agent, "/opt/planus", home, skillFiles)
			if err != nil {
				t.Fatal(err)
			}
			if got := read(t, log); got != want[1] {
				t.Fatalf("commands: %q, want %q", got, want[1])
			}
			if got := read(t, filepath.Join(home, want[2], "planus-today", "SKILL.md")); got != "today" {
				t.Fatalf("skill = %q", got)
			}
			if text := strings.Join(lines, "\n"); !strings.Contains(text, filepath.Join(home, want[2])) {
				t.Fatalf("lines %q do not name the skills folder", text)
			}
			put(t, filepath.Join(home, want[2], "planus-today", "SKILL.md"), "old")
			if _, err := Refresh(home, skillFiles); err != nil {
				t.Fatal(err)
			}
			if got := read(t, filepath.Join(home, want[2], "planus-today", "SKILL.md")); got != "today" {
				t.Fatalf("skill after the refresh = %q", got)
			}
		})
	}
	fakeHome(t)
	_, err := Setup("antigravity", "/opt/planus", t.TempDir(), skillFiles)
	wantError(t, err, "the command 'agy' is not in your PATH: install Antigravity first")
}

func TestSetupCodexAndOpencode(t *testing.T) {
	for agent, want := range map[string]string{
		"codex":    "codex mcp add planus -- /opt/planus mcp\n",
		"opencode": "opencode mcp add --global planus -- /opt/planus mcp\n",
	} {
		t.Run(agent, func(t *testing.T) {
			home := fakeHome(t)
			log := fakeProgram(t, agent, "")
			if _, err := Setup(agent, "/opt/planus", home, skillFiles); err != nil {
				t.Fatal(err)
			}
			if got := read(t, log); got != want {
				t.Fatalf("commands: %q, want %q", got, want)
			}
			if got := read(t, filepath.Join(home, ".agents", "skills", "planus-today", "SKILL.md")); got != "today" {
				t.Fatalf("skill = %q", got)
			}
			entries, _ := os.ReadDir(home)
			if len(entries) != 1 {
				t.Fatalf("home holds %v, want only .agents", entries)
			}
		})
	}
}

func TestSetupUnknownAgent(t *testing.T) {
	_, err := Setup("cursor", "/opt/planus", fakeHome(t), skillFiles)
	wantError(t, err, "unknown agent 'cursor': use claude, codex, opencode, gemini or antigravity")
}

func TestSetupMissingProgram(t *testing.T) {
	home := fakeHome(t)
	_, err := Setup("codex", "/opt/planus", home, skillFiles)
	if err == nil || err.Error() != "the command 'codex' is not in your PATH: install Codex first" {
		t.Fatalf("error = %v", err)
	}
}

func TestSetupAddFails(t *testing.T) {
	home := fakeHome(t)
	fakeProgram(t, "opencode", "echo no config; exit 1")
	_, err := Setup("opencode", "/opt/planus", home, skillFiles)
	wantError(t, err, "opencode mcp add")
	wantError(t, err, "no config")
	if _, err := os.Stat(filepath.Join(home, ".agents")); !os.IsNotExist(err) {
		t.Fatalf("skills must not be written: %v", err)
	}
}

func TestSetupKeepsLinkedSkill(t *testing.T) {
	home := fakeHome(t)
	fakeProgram(t, "codex", "")
	source := filepath.Join(t.TempDir(), "mine")
	put(t, filepath.Join(source, "SKILL.md"), "mine")
	link := filepath.Join(home, ".agents", "skills", "planus-today")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	lines, err := Setup("codex", "/opt/planus", home, skillFiles)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(link, "SKILL.md")); got != "mine" {
		t.Fatalf("linked skill = %q, want it unchanged", got)
	}
	text := strings.Join(lines, "\n")
	if !strings.Contains(text, "Left "+link+" unchanged: it is a symbolic link") || !strings.Contains(text, "Wrote 1 skill ") {
		t.Fatalf("lines: %s", text)
	}
}

func TestSetupWriteErrors(t *testing.T) {
	t.Run("a file where the skills folder must be", func(t *testing.T) {
		home := fakeHome(t)
		fakeProgram(t, "codex", "")
		put(t, filepath.Join(home, ".agents"), "a file")
		if _, err := Setup("codex", "/opt/planus", home, skillFiles); err == nil {
			t.Fatal("want an error")
		}
	})
	t.Run("an old skill that cannot be removed", func(t *testing.T) {
		home := fakeHome(t)
		fakeProgram(t, "codex", "")
		dir := filepath.Join(home, ".agents", "skills")
		put(t, filepath.Join(dir, "planus-review", "SKILL.md"), "old")
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o755) })
		_, err := Setup("codex", "/opt/planus", home, skillFiles)
		wantError(t, err, "planus-review")
	})
	t.Run("a skill folder with an invalid name", func(t *testing.T) {
		home := fakeHome(t)
		fakeProgram(t, "codex", "")
		_, err := Setup("codex", "/opt/planus", home, fstest.MapFS{"../SKILL.md": {Data: []byte("x")}})
		wantError(t, err, "invalid")
	})
	t.Run("skills that cannot be listed", func(t *testing.T) {
		home := fakeHome(t)
		fakeProgram(t, "codex", "")
		_, err := Setup("codex", "/opt/planus", home, os.DirFS(filepath.Join(home, "absent")))
		wantError(t, err, "no such file")
	})
}

func TestRefresh(t *testing.T) {
	home := fakeHome(t)
	agents := filepath.Join(home, ".agents", "skills")
	put(t, filepath.Join(agents, "planus-today", "old.md"), "old")
	put(t, filepath.Join(home, ".claude", "skills", "other", "SKILL.md"), "other")

	lines, err := Refresh(home, skillFiles)
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(agents, "planus-review", "SKILL.md")); got != "review" {
		t.Fatalf("skill = %q", got)
	}
	if _, err := os.Stat(filepath.Join(agents, "planus-today", "old.md")); !os.IsNotExist(err) {
		t.Fatalf("old file must not exist: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(home, ".claude", "skills"))
	if len(entries) != 1 {
		t.Fatalf("the Claude folder must stay as it was: %v", entries)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "Wrote 2 skills to "+agents) {
		t.Fatalf("lines: %q", lines)
	}
}

func TestRefreshNothingInstalled(t *testing.T) {
	home := fakeHome(t)
	lines, err := Refresh(home, skillFiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "planus setup") {
		t.Fatalf("lines: %q", lines)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatalf("home must stay empty: %v", entries)
	}
}

func TestRefreshErrors(t *testing.T) {
	home := fakeHome(t)
	_, err := Refresh(home, os.DirFS(filepath.Join(home, "absent")))
	wantError(t, err, "no such file")

	dir := filepath.Join(home, ".claude", "skills")
	put(t, filepath.Join(dir, "planus-today", "SKILL.md"), "old")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	_, err = Refresh(home, skillFiles)
	wantError(t, err, "planus-")
}
