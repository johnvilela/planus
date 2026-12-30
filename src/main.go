// Planus is a personal to-do manager: this is its command line.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/term"

	"planus/src/tools"
	"planus/src/ui"
)

// version is the version of this build, such as v0.1.0. A release sets
// it at build time; a build without it is "dev".
var version = "dev"

const help = `Planus: your tasks by day, week and month

Usage:
  planus                               In a terminal: the dashboard. Otherwise: today
  planus day|week|month [date]         The period that has the date (default today)
  planus add <title> [--desc T] [--date D] [--time HH:MM] [--priority P] [--tags "a b"] [--every R]
  planus <id>  |  planus show <id>     One task with its timeline
  planus edit <id> [--title T] [--desc T] [--tags "a b"] [--date D] [--time T] [--priority P] [--every R]
  planus comment <id> <text> [--date D] [--time T] [--priority P] [--reason]
  planus done|cancel|reopen <id> [text]
  planus sub <id> [title] [--done N] [--undo N] [--remove N]
                                       The subtasks of a task: add one, finish, open or remove
  planus search [text] [--tag T]
  planus delete <id> --yes
  planus init                          Create or migrate the database
  planus setup <claude|codex|opencode|gemini|antigravity>
                                       Connect an AI agent: MCP server and skills
  planus mcp                           Run the MCP server on stdin and stdout
  planus update [--check|--refresh]    Install the newest version
  planus version                       Show the version
  planus help                          Show this help

Values:
  D   today, tomorrow, friday, next friday, 2027-01-31 or 31/01/2027 (default today)
  T   a time as 9:30 or 14:00; 'none' removes it
  P   high, medium or low (default medium)
  R   day, week, 2 weeks, month, year or a weekday; 'none' ends the repeat.
      A weekday repeats on that day every week, whatever the date of the task

The title and the text are all the words that are not flags: quotes are not
necessary. A flag value with a space needs them: --every "2 weeks". Tags are
divided by spaces or commas. Write -- before a text with a word that starts with a dash:
'planus comment 12 -- -5 units arrived'. A comment with --date or --priority
moves the task and records the reason. 'planus comment 12 <text> --reason'
gives the reason of the last move afterwards. '--tags ""' removes the tags.
A subtask is one line of a to-do list inside a task: 'planus sub 12 Buy paint'
adds one and 'planus sub 12' shows them with the progress of the task. N is
the number of a subtask, or several: --done "1 3".
The repeat changes only on the open, current occurrence of a repeating task.
In a terminal, 'planus add', 'planus edit <id>' and 'planus comment <id>'
without more open a form.

The database is the file in the PLANUS_DB environment variable. Without
PLANUS_DB, it is ~/.planus/planus.db.
`

// streams holds the input and the outputs of a command.
type streams struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	// terminal is the output without the colour filter, for the dashboard.
	terminal io.Writer
	// interactive is true when input and output are terminals, so the
	// dashboard and the forms can open.
	interactive bool
	// now is the clock.
	now func() time.Time
}

var exit = os.Exit

func main() {
	output := colorprofile.NewWriter(os.Stdout, os.Environ())
	if os.Getenv("NO_COLOR") != "" {
		output.Profile = colorprofile.NoTTY
	}
	exit(run(os.Args[1:], streams{
		stdin: os.Stdin, stdout: output, stderr: os.Stderr, terminal: os.Stdout,
		interactive: term.IsTerminal(os.Stdout.Fd()) && term.IsTerminal(os.Stdin.Fd()),
		now:         time.Now,
	}))
}

// usageError is a mistake in the command line. It gives exit status 2.
type usageError string

func (e usageError) Error() string { return string(e) }

// run runs one command and returns the exit status: 0 for success, 2 for
// wrong usage, 1 for the other failures.
func run(args []string, std streams) int {
	name := "day"
	dashboard := len(args) == 0 && std.interactive
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	if _, err := strconv.ParseUint(name, 10, 0); err == nil {
		name, args = "show", append([]string{name}, args...)
	}
	err := command(name, args, dashboard, std)
	var usage usageError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &usage):
		fmt.Fprintf(std.stderr, "planus: %s: %v\nRun 'planus --help' for usage.\n", name, err)
		return 2
	}
	fmt.Fprintf(std.stderr, "planus: %s: %v\n", name, err)
	return 1
}

// commands has, for each command, the largest number of words it takes
// (-1 for a text of any length) and its flags.
var commands = map[string]struct {
	words int
	flags []string
}{
	"help": {}, "version": {}, "init": {}, "mcp": {},
	"setup":  {words: 1},
	"update": {flags: []string{"check", "refresh"}},
	"day":    {words: -1}, "week": {words: -1}, "month": {words: -1},
	"add":     {-1, []string{"desc", "date", "time", "priority", "tags", "every"}},
	"show":    {words: 1},
	"edit":    {1, []string{"title", "desc", "tags", "date", "time", "priority", "every"}},
	"comment": {-1, []string{"date", "time", "priority", "reason"}},
	"done":    {words: -1}, "cancel": {words: -1}, "reopen": {words: -1},
	"sub":    {-1, []string{"done", "undo", "remove"}},
	"search": {-1, []string{"tag"}},
	"delete": {1, []string{"yes"}},
}

var (
	aliases = map[string]string{"-h": "help", "--help": "help", "--version": "version"}
	// switches are the flags without a value.
	switches = []string{"check", "refresh", "yes", "reason"}
)

func command(name string, args []string, dashboard bool, std streams) error {
	if alias, ok := aliases[name]; ok {
		name = alias
	}
	spec, ok := commands[name]
	if !ok {
		return usageError("unknown command")
	}
	words, flags, err := parse(args, spec.flags)
	switch {
	case errors.Is(err, flag.ErrHelp):
		name = "help"
	case err != nil:
		return usageError(err.Error())
	case spec.words >= 0 && len(words) > spec.words:
		return usageError("unexpected argument: " + words[spec.words])
	}
	for _, flag := range []string{"date", "priority"} {
		if text, given := flags[flag]; given && strings.TrimSpace(text) == "" {
			return usageError("--" + flag + " needs a value")
		}
	}
	switch name {
	case "help":
		return write(std, help)
	case "version":
		return write(std, "planus "+version)
	case "init":
		return initialize(std)
	case "setup":
		return connect(std, words)
	case "update":
		return runUpdate(std, flags)
	}
	store, err := open(std)
	if err != nil {
		return err
	}
	switch {
	case dashboard:
		return ui.Run(store, std.stdin, std.terminal, "", 0)
	case name == "mcp":
		return tools.Server(store, version).Serve(std.stdin, std.stdout)
	case name == "add":
		return add(std, store, words, flags)
	case name == "search":
		found, err := store.Search(strings.Join(words, " "), flags["tag"])
		if err != nil {
			return err
		}
		return write(std, ui.List(found))
	case name == "day" || name == "week" || name == "month":
		return view(std, store, name, strings.Join(words, " "))
	}
	return change(std, store, name, words, flags)
}

// parse reads flags and words in any order. It returns the words and the
// flags that were given with their values, so an empty value is not an
// absent flag.
func parse(args, names []string) ([]string, map[string]string, error) {
	flags := flag.NewFlagSet("", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	for _, name := range names {
		if slices.Contains(switches, name) {
			flags.Bool(name, false, "")
		} else {
			flags.String(name, "", "")
		}
	}
	// After "--" all is text, also a word such as "-5".
	var words, text []string
	if at := slices.Index(args, "--"); at >= 0 {
		args, text = args[:at], args[at+1:]
	}
	for {
		if err := flags.Parse(args); err != nil {
			return nil, nil, err
		}
		if flags.NArg() == 0 {
			break
		}
		words = append(words, flags.Arg(0))
		args = flags.Args()[1:]
	}
	given := map[string]string{}
	flags.Visit(func(f *flag.Flag) { given[f.Name] = f.Value.String() })
	return append(words, text...), given, nil
}

// write prints a text to stdout, with one line break at its end.
func write(std streams, text string) error {
	if _, err := fmt.Fprintln(std.stdout, strings.TrimRight(text, "\n")); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	return nil
}
