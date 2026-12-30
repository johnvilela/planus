// Package setup connects Planus to AI agents: it registers the MCP server
// with the agent's own command and writes the Planus skills.
package setup

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Agent is an AI agent that Planus can be set up for.
type Agent struct {
	Key  string // the name for 'planus setup', for example claude
	Name string // the name for the user, for example Claude Code

	command string   // its command, when it is not the key
	skills  string   // its skills folder, below the home folder
	remove  []string // arguments that remove the server first, if add does not replace it
	add     []string // arguments that add the server, before the server command
}

var (
	claudeSkills = filepath.Join(".claude", "skills")
	// Codex and opencode both read ~/.agents/skills. Codex also reads
	// ~/.codex/skills: a skill in the two folders shows twice.
	// Gemini CLI reads it too.
	agentsSkills = filepath.Join(".agents", "skills")
	// The app, the CLI and the IDE of Antigravity share ~/.gemini/config.
	antigravitySkills = filepath.Join(".gemini", "config", "skills")
)

// Agents lists the agents that Setup accepts.
var Agents = []Agent{
	{Key: "claude", Name: "Claude Code", skills: claudeSkills,
		remove: []string{"mcp", "remove", "--scope", "user", "planus"},
		add:    []string{"mcp", "add", "--scope", "user", "planus", "--"}},
	{Key: "codex", Name: "Codex", skills: agentsSkills,
		add: []string{"mcp", "add", "planus", "--"}},
	{Key: "opencode", Name: "opencode", skills: agentsSkills,
		add: []string{"mcp", "add", "--global", "planus", "--"}},
	// The add of Gemini CLI and of Antigravity replaces the server.
	{Key: "gemini", Name: "Gemini CLI", skills: agentsSkills,
		add: []string{"mcp", "add", "--scope", "user", "planus"}},
	{Key: "antigravity", Name: "Antigravity", command: "agy", skills: antigravitySkills,
		add: []string{"mcp", "add", "planus"}},
}

// keys returns the keys of the agents, as "claude, codex or opencode".
func keys() string {
	var keys []string
	for _, a := range Agents {
		keys = append(keys, a.Key)
	}
	last := len(keys) - 1
	return strings.Join(keys[:last], ", ") + " or " + keys[last]
}

// Usage tells which agents Setup accepts.
func Usage() string { return "give an agent: " + keys() }

// Setup registers the MCP server 'binary mcp' with the agent and writes the
// skills to its skills folder below home. It returns lines for the user.
func Setup(agent, binary, home string, skills fs.FS) ([]string, error) {
	for _, a := range Agents {
		if a.Key != agent {
			continue
		}
		command := cmp.Or(a.command, a.Key)
		program, err := exec.LookPath(command)
		if err != nil {
			return nil, fmt.Errorf("the command '%s' is not in your PATH: install %s first", command, a.Name)
		}
		if a.remove != nil {
			// It fails when the server is absent.
			exec.Command(program, a.remove...).Run()
		}
		if out, err := exec.Command(program, append(a.add, binary, "mcp")...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("%s %s: %v: %s", command, strings.Join(a.add, " "), err, strings.TrimSpace(string(out)))
		}
		lines := []string{fmt.Sprintf("Added the MCP server 'planus' to %s: %s mcp", a.Name, binary)}
		written, err := writeSkills(filepath.Join(home, a.skills), skills)
		if err != nil {
			return nil, err
		}
		return append(append(lines, written...), "Start a new session of "+a.Name+" to use Planus."), nil
	}
	return nil, fmt.Errorf("unknown agent '%s': use %s", agent, keys())
}

// Refresh writes the skills again in each skills folder below home that
// already holds a Planus skill. It returns lines for the user.
func Refresh(home string, skills fs.FS) ([]string, error) {
	names, err := skillNames(skills)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, folder := range []string{claudeSkills, agentsSkills, antigravitySkills} {
		dir := filepath.Join(home, folder)
		for _, name := range names {
			if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
				continue
			}
			written, err := writeSkills(dir, skills)
			if err != nil {
				return nil, err
			}
			lines = append(lines, written...)
			break
		}
	}
	if lines == nil {
		lines = []string{"No agent has the Planus skills: run 'planus setup <agent>' to install them."}
	}
	return lines, nil
}

// skillNames returns the folders of the skills: one for each skill.
func skillNames(skills fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(skills, ".")
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

// writeSkills replaces the folder of each skill in dir and keeps all other
// skills. A skill folder that is a symbolic link stays as it is.
func writeSkills(dir string, skills fs.FS) ([]string, error) {
	names, err := skillNames(skills)
	if err != nil {
		return nil, err
	}
	var lines, written []string
	for _, name := range names {
		target := filepath.Join(dir, name)
		if info, err := os.Lstat(target); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			lines = append(lines, "Left "+target+" unchanged: it is a symbolic link.")
			continue
		}
		skill, err := fs.Sub(skills, name)
		if err != nil {
			return nil, err
		}
		// Start from an empty folder, so the files of an older version do not stay.
		if err := os.RemoveAll(target); err != nil {
			return nil, err
		}
		if err := os.CopyFS(target, skill); err != nil {
			return nil, err
		}
		written = append(written, name)
	}
	noun := "skills"
	if len(written) == 1 {
		noun = "skill"
	}
	return append([]string{fmt.Sprintf("Wrote %d %s to %s: %s", len(written), noun, dir, strings.Join(written, ", "))}, lines...), nil
}
