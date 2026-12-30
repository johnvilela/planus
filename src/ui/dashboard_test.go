package ui

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"planus/src/task"
)

// start opens the dashboard on the sample tasks.
func start(t *testing.T) (*fixture, tea.Model) {
	t.Helper()
	f := setup(t)
	f.sample()
	return f, dashboard(t, f, "", 0)
}

func dashboard(t *testing.T, f *fixture, open string, id uint) tea.Model {
	t.Helper()
	m, err := newModel(f.Store, open, id)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// press sends keys and fails when the dashboard asks to quit.
func press(t *testing.T, m tea.Model, msgs ...tea.Msg) tea.Model {
	t.Helper()
	m, quit := send(t, m, msgs...)
	if quit {
		t.Fatal("the dashboard quit")
	}
	return m
}

// selected returns the line of the task under the cursor.
func selected(m tea.Model) string {
	for _, line := range strings.Split(screen(m), "\n") {
		if strings.HasPrefix(line, "❯ ") {
			return line
		}
	}
	return ""
}

func TestDashboardShowsTheDay(t *testing.T) {
	_, m := start(t)
	if m.Init() != nil {
		t.Error("the dashboard starts a command")
	}
	if !m.(model).View().AltScreen {
		t.Error("the dashboard does not use the alternate screen")
	}
	out := screen(m)
	has(t, out, []string{
		"Planus", "[1 Day]", " 2 Week ", " 3 Month ", "Tue 29/12/2026", "Overdue", "Today",
		"❯   1 [!] Mon 28/12/2026       high   Pay rent #home #money", "    3 [ ]       low    Gym (every week)",
		"tab/1/2/3 view", "←/→ period", "t today", "↑/↓ move", "enter open", "a add", "e edit", "c comment/move",
		"d done", "x cancel", "r reopen", "D delete", "/ search", "q quit",
	}, []string{"Call mom", "[2 Week]"})
	if lines := strings.Split(out, "\n"); len(lines) != 24 {
		t.Errorf("%d lines, want the 24 of the default size:\n%s", len(lines), out)
	}
}

func TestDashboardChangesTheView(t *testing.T) {
	_, m := start(t)
	for _, step := range []struct {
		key  tea.Msg
		want []string
	}{
		{keyTab, []string{"[2 Week]", "Mon 28/12/2026 - Sun 03/01/2027", "Call mom"}},
		{keyTab, []string{"[3 Month]", "December 2026", "Call mom"}},
		{keyTab, []string{"[1 Day]", "Today"}},
		{keys("3")[0], []string{"[3 Month]", "December 2026"}},
		{keys("2")[0], []string{"[2 Week]", "Sun 03/01/2027"}},
		{keys("1")[0], []string{"[1 Day]", "Today"}},
	} {
		m = press(t, m, step.key)
		has(t, screen(m), step.want, nil)
	}
}

func TestDashboardChangesThePeriod(t *testing.T) {
	_, m := start(t)
	m = press(t, m, keyRight)
	has(t, screen(m), []string{"Wed 30/12/2026", "Nothing planned."}, []string{"Overdue", "Pay rent"})
	m = press(t, m, keyLeft, keyLeft)
	has(t, screen(m), []string{"Mon 28/12/2026", "Pay rent"}, []string{"Overdue", "Today"})
	m = press(t, m, keys("t")...)
	has(t, screen(m), []string{"Today", "Overdue"}, nil)

	m = press(t, m, keys("2")[0], keyRight)
	has(t, screen(m), []string{"Mon 04/01/2027 - Sun 10/01/2027", "[~]", "Gym"}, []string{"Pay rent"})
	m = press(t, m, keyLeft, keyLeft)
	has(t, screen(m), []string{"Mon 21/12/2026 - Sun 27/12/2026", "Nothing planned."}, nil)

	// A month after the 31st is the next month, not the one after it.
	m = press(t, m, keys("t1")...)
	m = press(t, m, keyRight, keyRight, keys("3")[0], keyRight, keyRight)
	has(t, screen(m), []string{"February 2027"}, nil)
	m = press(t, m, keyLeft)
	has(t, screen(m), []string{"January 2027"}, nil)
	m = press(t, m, keys("t")...)
	has(t, screen(m), []string{"December 2026"}, nil)
}

func TestDashboardMovesOverTheTasks(t *testing.T) {
	_, m := start(t)
	for _, step := range []struct {
		key  tea.Msg
		want string
	}{
		{keyUp, "Pay rent"}, {keyDown, "Write report"}, {keys("j")[0], "Old idea"}, {keyDown, "Gym"}, {keyDown, "Gym"},
		{keys("k")[0], "Old idea"}, {keyUp, "Write report"},
	} {
		m = press(t, m, step.key)
		if got := selected(m); !strings.Contains(got, step.want) {
			t.Errorf("the cursor is on %q, want %s", got, step.want)
		}
	}
}

func TestDashboardOpensTheDetails(t *testing.T) {
	f, m := start(t)
	if _, err := f.Change(2, task.Change{Text: "Waiting for the numbers"}); err != nil {
		t.Fatal(err)
	}
	m = press(t, m, keyDown, keyEnter)
	has(t, screen(m), []string{"#2 Write report", "Description  The yearly one", "Timeline", "Created", "Waiting for the numbers", "esc back"}, []string{"Pay rent", "a add"})

	// A small window scrolls, and stops at the last line.
	m = press(t, m, tea.WindowSizeMsg{Width: 60, Height: 6})
	has(t, screen(m), []string{"#2 Write report"}, []string{"Waiting"})
	m = press(t, m, keyDown, keys("j")[0])
	has(t, screen(m), []string{"Priority"}, []string{"#2 Write report", "Status"})
	m = press(t, m, slices.Repeat([]tea.Msg{keyDown}, 30)...)
	has(t, screen(m), []string{"Waiting for the numbers"}, nil)
	m = press(t, m, keyUp, keys("k")[0])
	has(t, screen(m), []string{"Timeline"}, []string{"Waiting"})
	m = press(t, m, slices.Repeat([]tea.Msg{keyUp}, 30)...)
	has(t, screen(m), []string{"#2 Write report"}, nil)

	m = press(t, m, keys("d")...)
	if f.get(2).Status != task.Open {
		t.Error("a key of the list changed the task from its details")
	}
	m = press(t, m, keyEscape, tea.WindowSizeMsg{Width: 80, Height: 24})
	has(t, screen(m), []string{"Pay rent", "Tue 29/12/2026"}, []string{"Timeline"})
	m = press(t, m, keyEnter)
	if _, quit := send(t, m, keys("q")...); !quit {
		t.Error("q does not quit from the details")
	}
}

func TestDashboardChangesTheStatus(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keys("d")...)
	if got := f.get(1).Status; got != task.Done {
		t.Errorf("status after d = %s", got)
	}
	has(t, screen(m), []string{"Pay rent: done"}, []string{"Overdue"})
	// The done task left the overdue ones: go to its day.
	m = press(t, m, keyLeft)
	if got := selected(m); !strings.Contains(got, "Pay rent") {
		t.Fatalf("the cursor is on %q", got)
	}
	m = press(t, m, keys("d")...)
	has(t, screen(m), []string{"nothing to change"}, []string{"Pay rent: done"})
	m = press(t, m, keys("r")...)
	if got := f.get(1).Status; got != task.Open {
		t.Errorf("status after r = %s", got)
	}
	has(t, screen(m), []string{"Pay rent: open", "[!]"}, []string{"nothing to change"})
	m = press(t, m, keys("x")...)
	if got := f.get(1).Status; got != task.Cancelled {
		t.Errorf("status after x = %s", got)
	}
	has(t, screen(m), []string{"Pay rent: cancelled", "[-]"}, nil)
	// The message leaves with the next key.
	m = press(t, m, keyDown)
	has(t, screen(m), nil, []string{"Pay rent: cancelled"})
}

func TestDashboardDeletesAfterAConfirmation(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keys("D")...)
	has(t, screen(m), []string{`Delete "Pay rent"? y/n`, "y delete"}, nil)
	m = press(t, m, keys("n")...)
	has(t, screen(m), []string{"Pay rent"}, []string{"Delete"})
	if _, err := f.Get(1); err != nil {
		t.Fatalf("n deleted the task: %v", err)
	}
	m = press(t, m, keys("d")...)
	if f.get(1).Status != task.Done {
		t.Error("the keys do not work after the confirmation")
	}
	m = press(t, m, keys("Dy")...)
	if _, err := f.Get(2); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("Get after D y: %v", err)
	}
	has(t, screen(m), []string{"Write report: deleted"}, []string{"[ ] 09:30"})
}

func TestDashboardLeavesTheCurrentTaskOnALaterRepeat(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keys("2")[0], keyRight)
	if got := selected(m); !strings.Contains(got, "3 [~]") {
		t.Fatalf("the cursor is on %q", got)
	}
	// The keys that change a task do nothing, and say which task to use.
	for _, key := range keys("dxrD") {
		m = press(t, m, key)
		has(t, screen(m), []string{"Later repeat: act on task 3, due Tue 29/12/2026", "3 [~]", "a add"}, []string{"Delete", "y delete"})
	}
	m = press(t, m, keys("y")...)
	if got := f.get(3); got.Status != task.Open || got.Repeat != "every week" || len(got.Events) != 1 {
		t.Errorf("a key on a later repeat changed the current task: %+v", got)
	}
	// The details and the forms open the current task, and say so.
	m = press(t, m, keyEnter)
	has(t, screen(m), []string{"Later repeat: this is task 3, due Tue 29/12/2026", "#3 Gym", "Date         Tue 29/12/2026"}, nil)
	m = press(t, m, keyEscape, keys("c")[0])
	has(t, screen(m), []string{"Comment on #3 Gym · later repeat: this is task 3, due Tue 29/12/2026"}, nil)
	m = press(t, m, keyEscape, keys("e")[0])
	has(t, screen(m), []string{"Edit task #3 · later repeat: this is task 3, due Tue 29/12/2026"}, nil)
	// A task that is not a later repeat has no such text.
	m = press(t, m, keyEscape, keyLeft, keys("e")[0])
	has(t, screen(m), []string{"Edit task #1"}, []string{"repeat:"})

	// The keys read the current task: an error of the store shows.
	m = press(t, m, keyEscape, keyRight)
	f.broken()
	for _, key := range append(keys("dDe"), keyEnter) {
		has(t, screen(press(t, m, key)), []string{"✗ sql: database is closed", "3 [~]", "a add"}, []string{"Later repeat", "Timeline", "Edit"})
	}
}

func TestDashboardSaysThatADeleteEndsTheRepeat(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keyDown, keyDown, keyDown, keys("d")[0])
	// Task 3 is done and task 6 is the current one of the repeat.
	m = press(t, m, keys("/gym")...)
	m = press(t, m, keyEnter)
	has(t, selected(m), []string{"3 [x]"}, nil)
	m = press(t, m, keys("D")...)
	has(t, screen(m), []string{`Delete "Gym"? y/n`}, []string{"repeat"})
	m = press(t, m, keys("n")[0], keyDown, keys("D")[0])
	has(t, screen(m), []string{`Delete "Gym"? This also ends its repeat (every week). y/n`}, nil)
	m = press(t, m, keys("y")...)
	if _, err := f.Get(6); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("Get after D y: %v", err)
	}
	if got := f.get(3); got.Repeat != "none" {
		t.Errorf("the repeat of the finished task is %q", got.Repeat)
	}
}

func TestDashboardCutsALongTitle(t *testing.T) {
	f := setup(t)
	long := "Prepare the slides and the numbers of the yearly review for the whole board"
	f.add(task.Task{Title: long, Date: "today", Tags: []string{"work"}, Repeat: "weekly"})
	f.add(task.Task{Title: "Gym", Date: "today", Tags: []string{"body"}})
	m := dashboard(t, f, "", 0)
	has(t, screen(m), []string{"❯   1 [ ]       medium Prepare the slides and the numbers of… #work (every week)\n", "Gym #body"}, nil)
	// The cut leaves no space before its mark.
	m = press(t, m, tea.WindowSizeMsg{Width: 81, Height: 24})
	has(t, screen(m), []string{"numbers of… #work (every week)"}, nil)
	// A window with room shows it all, and a narrow one keeps a part of the title.
	m = press(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	has(t, screen(m), []string{long + " #work (every week)"}, []string{"…"})
	m = press(t, m, tea.WindowSizeMsg{Width: 40, Height: 24})
	has(t, screen(m), []string{"medium Prepare the… #wor\n", "Gym #body"}, nil)
	// The texts outside the dashboard have no width.
	has(t, ansi.Strip(View(f.view(task.Day, "2026-12-29"), task.Day)), []string{long + " #work"}, nil)
}

func TestDashboardKeepsQuitInASmallWindow(t *testing.T) {
	_, m := start(t)
	m = press(t, m, tea.WindowSizeMsg{Width: 40, Height: 10})
	has(t, screen(m), []string{"q quit", "a add", "enter open"}, nil)
	m = press(t, m, keyEnter)
	has(t, screen(m), []string{"esc back", "q quit"}, nil)
	m = press(t, m, keyEscape, keys("a")[0])
	has(t, screen(m), []string{"esc cancel", "ctrl+s save", "ctrl+u clear"}, nil)
}

func TestDashboardSearches(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keys("/")...)
	has(t, screen(m), []string{"/ ", "enter search"}, []string{"a add"})
	m = press(t, m, keys("qd")...)
	m = press(t, m, keyEscape)
	has(t, screen(m), []string{"Today", "a add"}, []string{"Search", "/ qd"})
	if f.get(1).Status != task.Open {
		t.Error("a typed d closed a task")
	}

	m = press(t, m, keys("/")...)
	has(t, screen(m), nil, []string{"qd"})
	m = press(t, m, keys("mom")...)
	m = press(t, m, keyEnter)
	has(t, screen(m), []string{`Search "mom"`, "[/ Search]", " 1 Day ", "❯   4 [ ] Thu 31/12/2026       medium Call mom", "esc"}, []string{"Pay rent", "Today", "Tue 29/12/2026\n", "[1 Day]"})
	m = press(t, m, keys("d")...)
	if f.get(4).Status != task.Done {
		t.Error("d did not close the found task")
	}
	has(t, screen(m), []string{`Search "mom"`, "4 [x]"}, nil)
	m = press(t, m, keyEscape)
	has(t, screen(m), []string{"Today", "Pay rent", "[1 Day]"}, []string{"Search", "Call mom"})

	m = press(t, m, keys("/zebra")...)
	m = press(t, m, keyEnter)
	has(t, screen(m), []string{`Search "zebra"`, "No tasks found."}, []string{"Pay rent"})
	m = press(t, m, keyTab)
	has(t, screen(m), []string{"[2 Week]", "Pay rent"}, []string{"Search"})

	// A paste goes into the search, and an empty search is the view.
	m = press(t, m, keys("/")[0], tea.PasteMsg{Content: "rent"}, keyEnter)
	has(t, screen(m), []string{`Search "rent"`, "Pay rent"}, []string{"Gym"})
	m = press(t, m, keys("/")[0], keyEnter)
	has(t, screen(m), []string{"[2 Week]", "Gym"}, []string{"Search"})
}

func TestDashboardWithoutTasks(t *testing.T) {
	f := setup(t)
	m := dashboard(t, f, "", 0)
	m = press(t, m, keyDown, keyUp, keyEnter, keys("ecdxrD")[0], keys("c")[0], keys("d")[0], keys("x")[0], keys("r")[0], keys("D")[0], keys("y")[0])
	out := screen(m)
	has(t, out, []string{"Tue 29/12/2026", "Nothing planned.", "a add"}, []string{"Timeline", "Delete", "not found", "Edit"})
	m = press(t, m, tea.PasteMsg{Content: "ignored"})
	if screen(m) != out {
		t.Errorf("a paste changed the dashboard:\n%s", screen(m))
	}
}

func TestDashboardFitsTheWindow(t *testing.T) {
	_, m := start(t)
	for _, size := range [][2]int{{30, 8}, {60, 12}, {200, 50}, {12, 4}} {
		m = press(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]}, keyUp, keyUp, keyUp)
		for range 4 {
			out := screen(m)
			lines := strings.Split(out, "\n")
			if len(lines) != size[1] {
				t.Errorf("%dx%d: %d lines:\n%s", size[0], size[1], len(lines), out)
			}
			for _, line := range lines {
				if lipgloss.Width(line) > size[0] {
					t.Errorf("%dx%d: line is %d wide: %q", size[0], size[1], lipgloss.Width(line), line)
				}
			}
			if selected(m) == "" {
				t.Errorf("%dx%d: the task under the cursor is not on the screen:\n%s", size[0], size[1], out)
			}
			m = press(t, m, keyDown)
		}
	}
	// The form keeps its field on the screen.
	m = press(t, m, tea.WindowSizeMsg{Width: 40, Height: 6}, keys("a")[0], keyTab, keyTab, keyTab, keyTab, keyTab, keyTab)
	out := screen(m)
	has(t, out, []string{"❯ Repeat"}, []string{"Title"})
	if lines := strings.Split(out, "\n"); len(lines) != 6 {
		t.Errorf("small form has %d lines:\n%s", len(lines), out)
	}
}

func TestDashboardQuits(t *testing.T) {
	_, m := start(t)
	if _, quit := send(t, m, keys("q")...); !quit {
		t.Error("q does not quit")
	}
	if _, quit := send(t, m, keyQuit); !quit {
		t.Error("ctrl+c does not quit")
	}
	m = press(t, m, keys("a")...)
	if _, quit := send(t, m, keys("q")...); quit {
		t.Error("q quits from a form")
	}
	if _, quit := send(t, m, keyQuit); !quit {
		t.Error("ctrl+c does not quit from a form")
	}
}

func TestDashboardShowsTheErrorsOfTheStore(t *testing.T) {
	f, m := start(t)
	asked := press(t, m, keys("D")...)
	f.broken()
	has(t, screen(press(t, asked, keys("y")...)), []string{"✗ sql: database is closed", "Pay rent"}, []string{"Delete"})
	if _, err := newModel(f.Store, "", 0); err == nil {
		t.Error("no error from a dashboard on a closed database")
	}
	if err := Run(f.Store, strings.NewReader("q"), &bytes.Buffer{}, "", 0); err == nil {
		t.Error("no error from Run on a closed database")
	}
	// Each key says what failed and keeps the screen.
	for _, sequence := range [][]tea.Msg{
		keys("d"), keys("x"), keys("r"), keys("e"), keys("c"), keys("D"), {keyEnter}, {keyRight}, {keyTab}, append(keys("/rent"), keyEnter),
	} {
		next := press(t, m, sequence...)
		has(t, screen(next), []string{"✗", "database is closed", "Pay rent", "Tue 29/12/2026", "a add"}, []string{"Wed 30/12/2026", "Week]", "Search", "Timeline"})
	}
	// The form keeps what the user typed.
	m = press(t, m, keys("aBuy milk")...)
	m = press(t, m, keySave)
	has(t, screen(m), []string{"Add task", "Buy milk", "database is closed"}, nil)
}

// shared is an output that the test reads while the program writes.
type shared struct {
	sync.Mutex
	bytes.Buffer
}

func (s *shared) Write(p []byte) (int, error) {
	s.Lock()
	defer s.Unlock()
	return s.Buffer.Write(p)
}

func (s *shared) text() string {
	s.Lock()
	defer s.Unlock()
	return s.String()
}

func TestRun(t *testing.T) {
	f := setup(t)
	f.sample()
	// The keys come after the first frame, as from a user.
	in, typed := io.Pipe()
	var frames shared
	result := make(chan error)
	go func() { result <- Run(f.Store, in, &frames, "", 0) }()
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(frames.text(), "Pay rent"); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no dashboard in the output: %q", frames.text())
		}
	}
	typed.Write([]byte("dq"))
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if f.get(1).Status != task.Done {
		t.Error("the keys of the input did not reach the dashboard")
	}
	has(t, frames.text(), []string{"Planus", "Overdue", "q quit"}, nil)

	var out bytes.Buffer
	if err := Run(f.Store, strings.NewReader("Buy milk\x13"), &out, "add", 0); err != nil {
		t.Fatal(err)
	}
	if got := f.get(6); got.Title != "Buy milk" || got.Date != "2026-12-29" {
		t.Errorf("added %+v", got)
	}
	if err := Run(f.Store, strings.NewReader("Moved\t\x15friday\x13"), &out, "comment", 2); err != nil {
		t.Fatal(err)
	}
	if got := f.get(2); got.Date != "2027-01-01" || got.Events[1].Text != "Moved" {
		t.Errorf("commented %+v", got)
	}
	if err := Run(f.Store, strings.NewReader(" twice\x13"), &out, "edit", 2); err != nil {
		t.Fatal(err)
	}
	if got := f.get(2).Title; got != "Write report twice" {
		t.Errorf("edited title %q", got)
	}
	if err := Run(f.Store, strings.NewReader("q"), &out, "edit", 99); !errors.Is(err, task.ErrNotFound) {
		t.Errorf("edit of an unknown task: %v", err)
	}
}

func TestDashboardChangesTheSubtasks(t *testing.T) {
	f, m := start(t)
	space := tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	m = press(t, m, keyDown, keyEnter)
	has(t, screen(m), []string{"s add subtask", "space check"}, []string{"Subtasks"})
	// Without subtasks, their keys do nothing.
	m = press(t, m, space, keyTab, keys("X")[0])
	has(t, screen(m), []string{"#2 Write report"}, []string{"✗", "✓"})

	// Each enter adds a subtask; an empty one ends.
	m = press(t, m, keys("sOutline")...)
	has(t, screen(m), []string{"+ Outline", "enter add", "#2 Write report"}, nil)
	m = press(t, m, keyEnter)
	m = press(t, m, append(keys("Draft"), keyEnter, keyEnter)...)
	has(t, screen(m), []string{"Subtasks ░░░░░░░░░░░░░░░░░░░░ 0/2", "❯  1 [ ] Outline", "   2 [ ] Draft", "esc back"}, []string{"+ ", "enter add"})

	m = press(t, m, space)
	has(t, screen(m), []string{"██████████░░░░░░░░░░ 1/2", "❯  1 [x] Outline", "✓ Outline: done"}, nil)
	m = press(t, m, keyTab)
	has(t, screen(m), []string{"   1 [x] Outline", "❯  2 [ ] Draft"}, nil)
	m = press(t, m, keyTab, space)
	has(t, screen(m), []string{"❯  1 [ ] Outline", "✓ Outline: open"}, nil)
	if done, total := f.get(2).Progress(); done != 0 || total != 2 {
		t.Errorf("progress in the store = %d/%d, want 0/2", done, total)
	}

	// The cursor stays on the list after the last subtask goes.
	m = press(t, m, keyTab, keys("X")[0])
	has(t, screen(m), []string{"❯  1 [ ] Outline", "✓ Draft: removed"}, []string{"Draft\n"})

	// esc leaves the input without a subtask.
	m = press(t, m, append(keys("sNothing"), keyEscape)...)
	has(t, screen(m), []string{"0/1", "esc back"}, []string{"Nothing"})

	// The list shows the progress.
	list := press(t, m, keyEscape)
	has(t, screen(list), []string{"Write report ░░░░░ 0/1 #work", "a add"}, []string{"Timeline"})

	f.broken()
	has(t, screen(press(t, m, space)), []string{"✗ sql: database is closed", "❯  1 [ ] Outline"}, nil)
	has(t, screen(press(t, m, append(keys("sMore"), keyEnter)...)), []string{"✗ sql: database is closed", "esc back"}, []string{"enter add"})
	has(t, screen(press(t, m, keyEscape)), []string{"✗ sql: database is closed", "Pay rent"}, nil)
}
