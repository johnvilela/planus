package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"gorm.io/gorm"

	"planus/src/storage"
	"planus/src/task"
)

// fixture is a store on a new database, on Tuesday 2026-12-29 at 10:00.
type fixture struct {
	*task.Store
	t  *testing.T
	db *gorm.DB
}

func setup(t *testing.T) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "planus.db")
	if _, err := storage.Init(path, task.Models()...); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.Local)
	return &fixture{Store: task.New(db, func() time.Time { return now }), t: t, db: db}
}

func (f *fixture) add(t task.Task) task.Task {
	f.t.Helper()
	added, err := f.Add(t, "")
	if err != nil {
		f.t.Fatal(err)
	}
	return added
}

func (f *fixture) get(id uint) task.Task {
	f.t.Helper()
	got, err := f.Get(id)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// sample adds an overdue task (1), two tasks of today (2, and 3 that
// repeats each week), one of Thursday (4) and a cancelled one (5).
func (f *fixture) sample() {
	f.t.Helper()
	f.add(task.Task{Title: "Pay rent", Date: "yesterday", Priority: "high", Tags: []string{"money", "home"}})
	f.add(task.Task{Title: "Write report", Description: "The yearly one", Date: "today", Time: "9:30", Tags: []string{"work"}})
	f.add(task.Task{Title: "Gym", Date: "today", Priority: "low", Repeat: "weekly"})
	f.add(task.Task{Title: "Call mom", Date: "thursday"})
	f.add(task.Task{Title: "Old idea", Date: "today"})
	cancelled := task.Cancelled
	if _, err := f.Change(5, task.Change{Status: &cancelled}); err != nil {
		f.t.Fatal(err)
	}
}

// broken closes the database: every call of the store fails after it.
func (f *fixture) broken() {
	f.t.Helper()
	sql, err := f.db.DB()
	if err != nil {
		f.t.Fatal(err)
	}
	sql.Close()
}

func (f *fixture) view(unit, date string) task.View {
	f.t.Helper()
	v, err := f.View(task.Range(unit, date))
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

// has checks that a text has every wanted part and no absent one.
func has(t *testing.T, out string, want, absent []string) {
	t.Helper()
	for _, part := range want {
		if !strings.Contains(out, part) {
			t.Errorf("lacks %q:\n%s", part, out)
		}
	}
	for _, part := range absent {
		if strings.Contains(out, part) {
			t.Errorf("has %q:\n%s", part, out)
		}
	}
}

var (
	keyTab      = tea.KeyPressMsg{Code: tea.KeyTab}
	keyShiftTab = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	keyEnter    = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyEscape   = tea.KeyPressMsg{Code: tea.KeyEscape}
	keyLeft     = tea.KeyPressMsg{Code: tea.KeyLeft}
	keyRight    = tea.KeyPressMsg{Code: tea.KeyRight}
	keyUp       = tea.KeyPressMsg{Code: tea.KeyUp}
	keyDown     = tea.KeyPressMsg{Code: tea.KeyDown}
	keySave     = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	keyQuit     = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	keyClear    = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
)

// keys returns the key presses that type a text.
func keys(value string) []tea.Msg {
	var msgs []tea.Msg
	for _, r := range value {
		msgs = append(msgs, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return msgs
}

// send feeds messages to a model and reports whether it asked to quit.
func send(t *testing.T, m tea.Model, msgs ...tea.Msg) (tea.Model, bool) {
	t.Helper()
	quit := false
	for _, msg := range msgs {
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		quit = quit || quits(cmd)
	}
	return m, quit
}

// quits runs a command, but not one that waits as the blink of the
// cursor does, and reports whether it is tea.Quit.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	result := make(chan tea.Msg, 1)
	go func() { result <- cmd() }()
	select {
	case msg := <-result:
		_, quit := msg.(tea.QuitMsg)
		return quit
	case <-time.After(20 * time.Millisecond):
		return false
	}
}

// screen returns what a model shows, without colours.
func screen(m tea.Model) string { return ansi.Strip(m.(model).View().Content) }
