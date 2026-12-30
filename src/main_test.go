package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"planus/src/storage"
	"planus/src/task"
	"planus/src/ui"
)

// clock is the fixed time of the tests: Tuesday 29/12/2026.
func clock() time.Time { return time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC) }

type result struct {
	out, err string
	code     int
}

// start runs planus. In a terminal the input is Ctrl+C, which leaves the
// dashboard.
func start(interactive bool, args ...string) result {
	var out, errOut, screen bytes.Buffer
	code := run(args, streams{
		stdin: strings.NewReader("\x03"), stdout: &out, stderr: &errOut, terminal: &screen,
		interactive: interactive, now: clock,
	})
	return result{out.String(), errOut.String(), code}
}

// planus runs planus without a terminal.
func planus(args ...string) result { return start(false, args...) }

// ok checks a command that worked and its exact output.
func (r result) ok(t *testing.T, out string) {
	t.Helper()
	if r.code != 0 || r.err != "" || r.out != out {
		t.Fatalf("code %d\nstdout %q\nwant   %q\nstderr %q", r.code, r.out, out, r.err)
	}
}

// fails checks the exit code and a part of the error. A failed command
// prints nothing to stdout.
func (r result) fails(t *testing.T, code int, part string) {
	t.Helper()
	if r.code != code || !strings.Contains(r.err, part) || !strings.HasPrefix(r.err, "planus: ") || r.out != "" {
		t.Fatalf("code %d, want %d\nstderr %q\nwant   %q\nstdout %q", r.code, code, r.err, part, r.out)
	}
	if usage := strings.HasSuffix(r.err, "Run 'planus --help' for usage.\n"); usage != (code == 2) {
		t.Fatalf("usage hint = %v with code %d: %q", usage, code, r.err)
	}
}

// home makes an empty home folder and an empty PATH, and sets a database
// path that has no file yet.
func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("PLANUS_DB", filepath.Join(t.TempDir(), "planus.db"))
	return dir
}

// database makes a home with a database and returns its store.
func database(t *testing.T) *task.Store {
	t.Helper()
	home(t)
	planus("init").ok(t, "✓ Database created: "+os.Getenv("PLANUS_DB")+"\n")
	db, err := storage.Open(os.Getenv("PLANUS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	return task.New(db, clock)
}

func get(t *testing.T, store *task.Store, id uint) task.Task {
	t.Helper()
	found, err := store.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// page is what planus prints for a drawing of the ui.
func page(text string) string { return strings.TrimRight(text, "\n") + "\n" }

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestMain(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "stdout"))
	if err != nil {
		t.Fatal(err)
	}
	oldArgs, oldStdout, oldExit := os.Args, os.Stdout, exit
	defer func() { os.Args, os.Stdout, exit = oldArgs, oldStdout, oldExit }()
	code := -1
	os.Args, os.Stdout, exit = []string{"planus", "version"}, file, func(c int) { code = c }
	t.Setenv("NO_COLOR", "1")
	main()
	got, _ := os.ReadFile(file.Name())
	if code != 0 || string(got) != "planus dev\n" {
		t.Fatalf("code %d, stdout %q", code, got)
	}
}

func TestHelpAndVersion(t *testing.T) {
	for _, args := range [][]string{{"help"}, {"-h"}, {"--help"}, {"add", "--help"}, {"update", "-h"}} {
		r := planus(args...)
		r.ok(t, help)
		for _, word := range []string{"planus day|week|month", "add <title>", "show <id>", "edit <id>", "comment <id>", "done|cancel|reopen", "search", "delete <id> --yes", "init", "setup <claude|codex|opencode|gemini|antigravity>", "mcp", "update [--check|--refresh]", "version", "PLANUS_DB", `--every "2 weeks"`, "--reason"} {
			if !strings.Contains(r.out, word) {
				t.Errorf("help lacks %q", word)
			}
		}
	}
	planus("version").ok(t, "planus dev\n")
	planus("--version").ok(t, "planus dev\n")
}

func TestUsageErrors(t *testing.T) {
	database(t)
	r := planus("fly")
	if r.code != 2 || r.err != "planus: fly: unknown command\nRun 'planus --help' for usage.\n" {
		t.Fatalf("code %d, stderr %q", r.code, r.err)
	}
	planus("day", "--fast").fails(t, 2, "planus: day: flag provided but not defined: -fast")
	planus("init", "now").fails(t, 2, "planus: init: unexpected argument: now")
	planus("show", "1", "2").fails(t, 2, "unexpected argument: 2")
	planus("show").fails(t, 2, "give a task id")
	planus("done", "first").fails(t, 2, "invalid task id: first")
	planus("add").fails(t, 2, "give a title")
	planus("add", "--date", "friday").fails(t, 2, "give a title")
}

func TestDatabase(t *testing.T) {
	home(t)
	path := os.Getenv("PLANUS_DB")
	planus().fails(t, 1, "planus: day: database not found: "+path+". Run 'planus init' to create it\n")
	planus("init").ok(t, "✓ Database created: "+path+"\n")
	planus("init").ok(t, "✓ Database up to date: "+path+"\n")
	planus("add", "Keep me").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("init").ok(t, "✓ Database up to date: "+path+"\n")
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	kept := get(t, task.New(db, clock), 1)
	planus("1").ok(t, page(ui.Task(kept)))
	planus("show", "1").ok(t, page(ui.Task(kept)))
	planus("show", "99").fails(t, 1, "planus: show: task not found: 99\n")

	// A folder is not a database.
	t.Setenv("PLANUS_DB", t.TempDir())
	planus("init").fails(t, 1, "planus: init: ")
	planus("week").fails(t, 1, "planus: week: ")

	// Without PLANUS_DB the database is in the home folder.
	t.Setenv("PLANUS_DB", "")
	planus("init").ok(t, "✓ Database created: "+filepath.Join(os.Getenv("HOME"), ".planus", "planus.db")+"\n")
	t.Setenv("HOME", "")
	planus("init").fails(t, 1, "find home directory")
	planus("day").fails(t, 1, "find home directory")

	// A development build has its own database.
	devDatabase = filepath.Join(t.TempDir(), "dev.db")
	defer func() { devDatabase = "" }()
	planus("init").ok(t, "✓ Database created: "+devDatabase+"\n")
	t.Setenv("PLANUS_DB", path)
	planus("init").ok(t, "✓ Database up to date: "+path+"\n")
}

func TestViews(t *testing.T) {
	store := database(t)
	planus("add", "Today").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("add", "Friday", "--date", "friday").ok(t, "Task 2 created: Fri 01/01/2027, medium\n")
	for _, test := range []struct {
		args           []string
		unit, from, to string
	}{
		{nil, task.Day, "2026-12-29", "2026-12-29"},
		{[]string{"day"}, task.Day, "2026-12-29", "2026-12-29"},
		{[]string{"day", "next", "friday"}, task.Day, "2027-01-01", "2027-01-01"},
		{[]string{"week"}, task.Week, "2026-12-28", "2027-01-03"},
		{[]string{"week", "10/01/2027"}, task.Week, "2027-01-04", "2027-01-10"},
		{[]string{"month"}, task.Month, "2026-12-01", "2026-12-31"},
		{[]string{"month", "2027-02-10"}, task.Month, "2027-02-01", "2027-02-28"},
	} {
		view, err := store.View(test.from, test.to)
		if err != nil {
			t.Fatal(err)
		}
		planus(test.args...).ok(t, page(ui.View(view, test.unit)))
	}
	planus("day", "someday").fails(t, 1, `planus: day: invalid date "someday"`)
	// A date out of the range Planus takes, also as the end of a period.
	planus("month", "9999-12-01").fails(t, 1, "the year must be from 1970 to 2200")
	planus("week", "2200-12-31").fails(t, 1, "the year must be from 1970 to 2200")

	found, _ := store.Search("friday", "")
	planus("search", "friday").ok(t, page(ui.List(found)))
	planus("search", "--tag", "none").ok(t, page(ui.List(nil)))
	all, _ := store.Search("", "")
	planus("search").ok(t, page(ui.List(all)))
	planus("edit", "1", "--tags", "errand").ok(t, "Task 1: tags none -> errand\n")
	tagged, _ := store.Search("", "errand")
	planus("search", "--tag", "errand").ok(t, page(ui.List(tagged)))
}

func TestAdd(t *testing.T) {
	store := database(t)
	planus("add", "Buy", "milk").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("add", "--every", "monday", "--time", "9:00", "Weekly", "review").ok(t, "Task 2 created: Mon 04/01/2027 09:00, medium, every week\n")
	planus("add", "Gym", "--every", "tuesday").ok(t, "Task 3 created: Tue 29/12/2026, medium, every week\n")
	planus("add", "Rent", "--every", "month").ok(t, "Task 4 created: Tue 29/12/2026, medium, every month\n")
	planus("add", "Call", "--every", "monday", "--date", "tomorrow").ok(t, "Task 5 created: Wed 30/12/2026, medium, every week\n")
	planus("add", "--date", "friday", "--priority", "HIGH", "--tags", "Home #bills", "--desc", "the rent", "Pay").ok(t, "Task 6 created: Fri 01/01/2027, high\n")

	first, last := get(t, store, 1), get(t, store, 6)
	if first.Title != "Buy milk" || first.Date != "2026-12-29" || first.Status != task.Open {
		t.Fatalf("task 1 = %+v", first)
	}
	if last.Title != "Pay" || last.Description != "the rent" || strings.Join(last.Tags, " ") != "bills home" {
		t.Fatalf("task 6 = %+v", last)
	}
	// A weekday rule repeats on its weekday, also with a date of another one.
	if call := get(t, store, 5); call.Date != "2026-12-30" || call.Slot != "2026-12-28" {
		t.Fatalf("task 5 = %+v, want the slot of the Monday before", call)
	}
	planus("done", "5").ok(t, "Task 5 done. Next: task 7 on Mon 04/01/2027.\n")
	// Commas and spaces divide tags.
	planus("add", "Tagged", "--tags", "a,b Work").ok(t, "Task 8 created: Tue 29/12/2026, medium\n")
	if tagged := get(t, store, 8); strings.Join(tagged.Tags, " ") != "a b work" {
		t.Fatalf("tags = %q", tagged.Tags)
	}
	planus("add", "Bad", "--priority", "urgent").fails(t, 1, `planus: add: invalid priority "urgent"`)
	planus("add", "Bad", "--priority", "").fails(t, 2, "planus: add: --priority needs a value")
	planus("add", "Bad", "--date", " ").fails(t, 2, "planus: add: --date needs a value")
	planus("add", "Bad", "--date", "9999-12-31", "--every", "day").fails(t, 1, "the year must be from 1970 to 2200")
	planus("add", "Bad", "--every", "sometimes").fails(t, 1, "invalid repeat")
	if _, err := store.Get(9); err == nil {
		t.Fatal("a bad add created a task")
	}
}

func TestEdit(t *testing.T) {
	store := database(t)
	planus("add", "Buy", "milk").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("edit", "1", "--date", "friday", "--priority", "high").ok(t, "Task 1: date Tue 29/12/2026 -> Fri 01/01/2027, priority medium -> high\n")
	planus("edit", "--title", "Buy oat milk", "1", "--desc", "2 litres", "--tags", "shop food").ok(t, "Task 1: title Buy milk -> Buy oat milk, description none -> 2 litres, tags none -> food shop\n")
	planus("edit", "1", "--tags", "").ok(t, "Task 1: tags food shop -> none\n")
	planus("edit", "1", "--time", "14:30").ok(t, "Task 1: time none -> 14:30\n")
	planus("edit", "1", "--time", "none", "--every", "2 weeks").ok(t, "Task 1: time 14:30 -> none, repeat none -> every 2 weeks\n")
	planus("edit", "1", "--every", "none").ok(t, "Task 1: repeat every 2 weeks -> none\n")
	planus("edit", "1", "--title", "Buy oat milk").ok(t, "Task 1: nothing changed\n")

	got := get(t, store, 1)
	if got.Title != "Buy oat milk" || got.Description != "2 litres" || got.Tags != nil || got.Date != "2027-01-01" || got.Time != "" || got.Priority != task.High || got.Moves != 1 {
		t.Fatalf("task 1 = %+v", got)
	}
	// The move has no text: the edit records only the values.
	if moved := got.Events[1]; moved.Text != "" || moved.OldDate != "2026-12-29" || moved.NewPriority != task.High {
		t.Fatalf("event = %+v", moved)
	}

	// The same rule again is not an error, and the rest is saved. Another
	// weekday is a change.
	planus("add", "Gym", "--every", "week").ok(t, "Task 2 created: Tue 29/12/2026, medium, every week\n")
	planus("edit", "2", "--priority", "high", "--every", "week").ok(t, "Task 2: priority medium -> high\n")
	planus("edit", "2", "--every", "weekly").ok(t, "Task 2: nothing changed\n")
	planus("edit", "2", "--every", "monday").ok(t, "Task 2: repeat every week -> every monday\n")
	planus("done", "2").ok(t, "Task 2 done. Next: task 3 on Mon 04/01/2027.\n")
	// The repeat changes on the current occurrence, which is open.
	planus("edit", "2", "--every", "none").fails(t, 1, "planus: edit: task 2 is a past occurrence: change the repeat on task 3\n")
	planus("edit", "1", "--priority", "").fails(t, 2, "planus: edit: --priority needs a value")

	planus("edit", "1").fails(t, 2, "planus: edit: nothing to change: give a flag")
	planus("edit", "1", "now").fails(t, 2, "unexpected argument: now")
	planus("edit", "99", "--title", "x").fails(t, 1, "planus: edit: task not found: 99\n")
	planus("edit", "1", "--date", "someday").fails(t, 1, "invalid date")
	planus("edit", "1", "--every", "sometimes").fails(t, 1, "invalid repeat")
	planus("edit", "1", "--title", strings.Repeat("x", 101)).fails(t, 1, "title is too long")

	// A later part that fails undoes the earlier ones.
	planus("edit", "1", "--date", "monday", "--every", "sometimes").fails(t, 1, "invalid repeat")
	planus("edit", "1", "--priority", "low", "--every", "week", "--title", strings.Repeat("x", 101)).fails(t, 1, "title is too long")
	if after := get(t, store, 1); after.Date != got.Date || after.Priority != got.Priority || after.Repeat != "none" || len(after.Events) != len(got.Events) {
		t.Fatalf("after the failed edits task 1 = %+v, want %+v", after, got)
	}
}

func TestComment(t *testing.T) {
	store := database(t)
	planus("add", "Order", "parts").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("comment", "1", "--", "-5", "units", "-3", "arrived").ok(t, "Task 1: comment added\n")
	planus("comment", "1", "No", "time", "today", "--date", "friday", "--priority", "high").ok(t, "Task 1: comment added, date Tue 29/12/2026 -> Fri 01/01/2027, priority medium -> high\n")
	planus("comment", "1", "--time", "8:00").ok(t, "Task 1: time none -> 08:00\n")

	events := get(t, store, 1).Events
	if len(events) != 4 || events[1].Text != "-5 units -3 arrived" || events[2].Text != "No time today" || !events[2].Moved() {
		t.Fatalf("events = %+v", events)
	}
	// A reason given after a move goes to the move.
	planus("edit", "1", "--date", "monday").ok(t, "Task 1: date Fri 01/01/2027 -> Mon 04/01/2027\n")
	planus("comment", "1", "The", "shop", "was", "closed", "--reason").ok(t, "Task 1: reason recorded\n")
	if events = get(t, store, 1).Events; len(events) != 5 || events[4].Text != "The shop was closed" || !events[4].Moved() {
		t.Fatalf("events = %+v", events)
	}
	planus("comment", "1", "Again", "--reason").fails(t, 1, "already has a reason")
	planus("comment", "1", "--reason").fails(t, 1, "nothing to change")
	planus("comment", "1").fails(t, 2, "planus: comment: nothing to change: give a text or a flag")
	planus("comment", "1", "-5", "units").fails(t, 2, "flag provided but not defined: -5")
	planus("comment", "99", "hello").fails(t, 1, "task not found: 99")
}

func TestStatus(t *testing.T) {
	store := database(t)
	planus("add", "One").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("add", "Two").ok(t, "Task 2 created: Tue 29/12/2026, medium\n")
	planus("add", "Review", "--every", "monday").ok(t, "Task 3 created: Mon 04/01/2027, medium, every week\n")

	planus("done", "1").ok(t, "Task 1 done.\n")
	planus("done", "1").fails(t, 1, "planus: done: nothing to change")
	planus("reopen", "1", "not", "really").ok(t, "Task 1 reopened.\n")
	planus("cancel", "2", "no", "need").ok(t, "Task 2 cancelled.\n")
	planus("done", "3").ok(t, "Task 3 done. Next: task 4 on Mon 11/01/2027.\n")

	// Only the change that creates the next occurrence names it.
	planus("reopen", "3").ok(t, "Task 3 reopened.\n")
	planus("done", "3").ok(t, "Task 3 done.\n")

	one, two := get(t, store, 1), get(t, store, 2)
	if one.Status != task.Open || one.Events[2].Text != "not really" || two.Status != task.Cancelled || two.Events[1].Text != "no need" {
		t.Fatalf("tasks = %+v, %+v", one, two)
	}
	if next := get(t, store, 4); next.Date != "2027-01-11" || next.Status != task.Open {
		t.Fatalf("next = %+v", next)
	}
}

func TestDelete(t *testing.T) {
	store := database(t)
	planus("add", "Gone").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("delete", "1").fails(t, 2, "planus: delete: add --yes to delete the task and its timeline")
	get(t, store, 1)
	planus("delete", "1", "--yes").ok(t, "Task 1 deleted.\n")
	if _, err := store.Get(1); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("task 1 after the delete: %v", err)
	}
	planus("delete", "1", "--yes").fails(t, 1, "planus: delete: task not found: 1\n")

	// The delete of the current occurrence of a series ends its repeat.
	planus("add", "Daily", "--every", "day").ok(t, "Task 2 created: Tue 29/12/2026, medium, every day\n")
	planus("done", "2").ok(t, "Task 2 done. Next: task 3 on Wed 30/12/2026.\n")
	planus("delete", "2", "--yes").ok(t, "Task 2 deleted.\n")
	planus("delete", "3", "--yes").ok(t, "Task 3 deleted. Its repeat ended: no next occurrence comes.\n")

	// A database that is read-only keeps its tasks.
	planus("add", "Stays").ok(t, "Task 4 created: Tue 29/12/2026, medium\n")
	if err := os.Chmod(os.Getenv("PLANUS_DB"), 0o400); err != nil {
		t.Fatal(err)
	}
	planus("delete", "4", "--yes").fails(t, 1, "readonly database")
}

// A database without tables makes every read and write of the store fail.
// The store fails on a task that cannot be read and on a table that
// takes no row.
func TestStoreFailures(t *testing.T) {
	database(t)
	planus("add", "x", "--every", "day").ok(t, "Task 1 created: Tue 29/12/2026, medium, every day\n")
	db, err := storage.Open(os.Getenv("PLANUS_DB"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE series SET every = 'often'; CREATE TRIGGER broken BEFORE INSERT ON tasks BEGIN SELECT RAISE(ABORT, 'broken'); END").Error; err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{}, {"month"}, {"search", "x"}, {"add", "x"}, {"1"}, {"sub", "1", "x"}, {"edit", "1", "--title", "x"}, {"done", "1"}, {"delete", "1", "--yes"}} {
		planus(args...).fails(t, 1, "planus: ")
	}
}

func TestWriteFailure(t *testing.T) {
	database(t)
	var errOut bytes.Buffer
	code := run([]string{"week"}, streams{stdout: broken{}, stderr: &errOut, now: clock})
	if code != 1 || errOut.String() != "planus: week: write output: disk full\n" {
		t.Fatalf("code %d, stderr %q", code, errOut.String())
	}
}

func TestTerminal(t *testing.T) {
	store := database(t)
	planus("add", "One").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	for _, args := range [][]string{{}, {"add"}, {"edit", "1"}, {"comment", "1"}} {
		start(true, args...).ok(t, "")
	}
	// With values the commands do not open a form.
	start(true, "add", "Two").ok(t, "Task 2 created: Tue 29/12/2026, medium\n")
	start(true, "edit", "1", "--priority", "low").ok(t, "Task 1: priority medium -> low\n")
	start(true, "add", "--date", "friday").fails(t, 2, "give a title")
	start(true, "edit", "9").fails(t, 1, "task not found: 9")
	view, _ := store.View("today", "today")
	start(true, "day").ok(t, page(ui.View(view, task.Day)))
}

func TestMCP(t *testing.T) {
	database(t)
	var out, errOut bytes.Buffer
	request := `{"jsonrpc":"2.0","id":7,"method":"initialize","params":{}}` + "\n"
	code := run([]string{"mcp"}, streams{stdin: strings.NewReader(request), stdout: &out, stderr: &errOut, now: clock})
	if code != 0 || !strings.Contains(out.String(), `"id":7`) || errOut.Len() > 0 {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
}

// program puts a fake program in the PATH of the test.
func program(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(os.Getenv("PATH"), name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestSetup(t *testing.T) {
	dir := home(t)
	log := filepath.Join(t.TempDir(), "log")
	program(t, "claude", `echo "$*" >> '`+log+`'`)
	// Without a database the setup works and tells how to create it.
	r := planus("setup", "claude")
	if r.code != 0 || !strings.Contains(r.out, "Added the MCP server 'planus' to Claude Code") || !strings.HasSuffix(r.out, "Start a new session of Claude Code to use Planus.\nThe database does not exist yet: run 'planus init' to create it.\n") {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
	planus("init")
	if r = planus("setup", "claude"); r.code != 0 || !strings.HasSuffix(r.out, "Start a new session of Claude Code to use Planus.\n") {
		t.Fatalf("with a database: code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "skills", "planus-plan", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if calls, _ := os.ReadFile(log); !strings.Contains(string(calls), "mcp add --scope user planus -- ") || !strings.HasSuffix(string(calls), " mcp\n") {
		t.Fatalf("calls = %q", calls)
	}

	program(t, "codex", "echo no network >&2\nexit 1")
	planus("setup", "codex").fails(t, 1, "planus: setup: codex mcp add planus --: exit status 1: no network")
	planus("setup", "opencode").fails(t, 1, "the command 'opencode' is not in your PATH")
	planus("setup").fails(t, 2, "planus: setup: give an agent: claude, codex, opencode, gemini or antigravity")
	planus("setup", "claude", "codex").fails(t, 2, "unexpected argument: codex")
	t.Setenv("HOME", "")
	planus("setup", "claude").fails(t, 1, "$HOME is not defined")
}

// releases is a fake of GitHub that has one release.
func releases(t *testing.T, latest string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"tag_name": "` + latest + `"}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv("PLANUS_UPDATE_SOURCE", server.URL)
}

func TestUpdate(t *testing.T) {
	home(t)
	releases(t, "v0.2.0")
	planus("update").fails(t, 1, "planus: update: this build has no version (dev)")
	version = "v0.2.0"
	defer func() { version = "dev" }()
	planus("update").ok(t, "✓ Planus v0.2.0 is up to date\n")
	version = "v0.1.0"
	planus("update", "--check").ok(t, "Planus v0.2.0 is available. You have v0.1.0.\nRun 'planus update' to install it.\n")
	planus("update", "--check", "--refresh").fails(t, 2, "planus: update: give --check or --refresh, not the two")
	planus("update", "now").fails(t, 2, "unexpected argument: now")

	devDatabase = filepath.Join(t.TempDir(), "dev.db")
	defer func() { devDatabase = "" }()
	planus("update").fails(t, 1, "a development build does not update")
}

const restart = "Start a new session of your AI agents: open sessions keep the old skills and tools.\n"

func TestRefresh(t *testing.T) {
	dir := home(t)
	path := os.Getenv("PLANUS_DB")
	noSkills := "No agent has the Planus skills: run 'planus setup <agent>' to install them.\n"

	// Without a database and without skills there is nothing to do.
	planus("update", "--refresh").ok(t, noSkills+restart)
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the refresh created a database")
	}

	// An agent that has a skill gets all of them again.
	skill := filepath.Join(dir, ".agents", "skills", "planus-plan")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	planus("init").ok(t, "✓ Database created: "+path+"\n")
	r := planus("update", "--refresh")
	if r.code != 0 || !strings.HasPrefix(r.out, "Wrote 2 skills to "+filepath.Dir(skill)) || !strings.HasSuffix(r.out, restart) || strings.Contains(r.out, "Database") {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
	if _, err := os.Stat(filepath.Join(skill, "SKILL.md")); err != nil {
		t.Fatal(err)
	}
	if copies, _ := filepath.Glob(path + ".backup-*"); copies != nil {
		t.Fatalf("a database that is up to date got a copy: %v", copies)
	}
	os.RemoveAll(filepath.Join(dir, ".agents"))

	// A skills folder that is read-only cannot get the skills again.
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(filepath.Dir(skill), 0o500)
	defer os.Chmod(filepath.Dir(skill), 0o755)
	if r = planus("update", "--refresh"); r.code != 1 || !strings.Contains(r.err, "permission denied") || r.out != restart {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}

	t.Setenv("HOME", "")
	if r = planus("update", "--refresh"); r.code != 1 || r.err != "planus: update: $HOME is not defined\n" || r.out != restart {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
}

// old makes the database of an older version: it lacks tables.
func old(t *testing.T) (path, backup string) {
	t.Helper()
	home(t)
	path = os.Getenv("PLANUS_DB")
	if _, err := storage.Init(path, &task.Series{}); err != nil {
		t.Fatal(err)
	}
	return path, path + ".backup-20261229-100000"
}

func TestRefreshMigrates(t *testing.T) {
	path, backup := old(t)
	planus("day").fails(t, 1, "planus: day: the database "+path+" is from an older version. Run 'planus init' to update it\n")
	before, _ := os.ReadFile(path)
	planus("update", "--refresh").ok(t, "✓ Database updated: "+path+"\nCopy of the database: "+backup+"\nDelete it when the new version works for you.\n"+
		"No agent has the Planus skills: run 'planus setup <agent>' to install them.\n"+restart)
	if copied, _ := os.ReadFile(backup); !bytes.Equal(copied, before) {
		t.Fatal("the copy is not the database from before")
	}
	planus("add", "Works").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
}

func TestRefreshFailures(t *testing.T) {
	// The copy cannot be written: the database stays as it is.
	path, backup := old(t)
	if err := os.Mkdir(backup, 0o755); err != nil {
		t.Fatal(err)
	}
	r := planus("update", "--refresh")
	if r.code != 1 || !strings.Contains(r.err, "planus: update: copy the database: ") || !strings.HasSuffix(r.out, restart) {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
	planus("day").fails(t, 1, "is from an older version")

	// The migration fails on a database that is read-only.
	path, backup = old(t)
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	r = planus("update", "--refresh")
	if r.code != 1 || !strings.Contains(r.err, "The database could not be put back") || !strings.Contains(r.err, "The copy of the database from before is "+backup) {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}

	// The migration fails after it changed the database: two tasks of a
	// series have the same slot. The database comes back as it was.
	path, backup = old(t)
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE tasks (id integer PRIMARY KEY, series_id integer, slot text); INSERT INTO tasks (series_id, slot) VALUES (1, 'x'), (1, 'x')").Error; err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	r = planus("update", "--refresh")
	if r.code != 1 || !strings.Contains(r.err, "The database is as it was before. Its copy is "+backup) {
		t.Fatalf("code %d, stdout %q, stderr %q", r.code, r.out, r.err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
		t.Fatal("the failed migration changed the database")
	}

	// A folder is not a database.
	t.Setenv("PLANUS_DB", t.TempDir())
	if r = planus("update", "--refresh"); r.code != 1 || !strings.HasPrefix(r.err, "planus: update: ") {
		t.Fatalf("code %d, stderr %q", r.code, r.err)
	}
	t.Setenv("PLANUS_DB", "")
	t.Setenv("HOME", "")
	if r = planus("update", "--refresh"); r.code != 1 || !strings.Contains(r.err, "find home directory") {
		t.Fatalf("code %d, stderr %q", r.code, r.err)
	}
}

func TestSub(t *testing.T) {
	store := database(t)
	planus("add", "Paint", "the", "room").ok(t, "Task 1 created: Tue 29/12/2026, medium\n")
	planus("sub", "1").ok(t, "#1 Paint the room\nNo subtasks.\n")
	shown := func() string { return "#1 Paint the room\n" + page(ui.Subtasks(get(t, store, 1))) }
	titles := func() string {
		var titles []string
		for _, sub := range get(t, store, 1).Subtasks {
			titles = append(titles, map[bool]string{true: "x ", false: "- "}[sub.Done]+sub.Title)
		}
		return strings.Join(titles, ", ")
	}
	planus("sub", "1", "Buy", "paint").ok(t, shown())
	planus("sub", "1", "Clean").ok(t, shown())
	planus("sub", "1", "Paint the wall", "--done", "1,2").ok(t, shown())
	if got := titles(); got != "x Buy paint, x Clean, - Paint the wall" {
		t.Fatalf("subtasks = %s", got)
	}
	planus("sub", "1", "--undo", "1", "--remove", "2 3").ok(t, shown())
	if got := titles(); got != "- Buy paint" {
		t.Fatalf("subtasks = %s", got)
	}
	planus("sub", "1").ok(t, shown())
	if out := planus("1").out; !strings.Contains(out, "Subtasks") || !strings.Contains(out, "Buy paint") {
		t.Fatalf("the task shows no subtasks: %q", out)
	}
	if out := planus("help").out; !strings.Contains(out, "planus sub <id>") {
		t.Fatal("the help has no sub command")
	}

	planus("sub").fails(t, 2, "give a task id")
	planus("sub", "1", "--done", "x").fails(t, 2, "--done needs subtask numbers: x")
	planus("sub", "1", "--done", "9").fails(t, 1, "task 1 has no subtask 9")
	planus("sub", "1", "--done", "").fails(t, 1, "nothing to change")
	planus("sub", "9", "a").fails(t, 1, "task not found: 9")
}
