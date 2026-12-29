package ui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"planus/src/task"
)

func TestFormAddsATask(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keys("a")...)
	has(t, screen(m), []string{
		"Add task", "❯ Title", "Description", "Date", "29/12/2026", "Time", "Priority", "Tags", "Repeat",
		"enter next, save on the last", "ctrl+s save", "esc cancel",
	}, []string{"Pay rent", "a add"})
	for _, value := range []string{"Buy milk", "Two litres", "friday", "9:30", "high", "home, #food shop", "2 weeks"} {
		m = press(t, m, keyClear)
		m = press(t, m, keys(value)...)
		m = press(t, m, keyEnter)
	}
	got := f.get(6)
	if got.Title != "Buy milk" || got.Description != "Two litres" || got.Date != "2027-01-01" || got.Time != "09:30" ||
		got.Priority != task.High || !slices.Equal(got.Tags, []string{"food", "home", "shop"}) || got.Repeat != "every 2 weeks" {
		t.Errorf("added %+v", got)
	}
	has(t, screen(m), []string{"Saved", "Today", "a add"}, []string{"Add task"})

	// The form starts on the day of the view.
	m = press(t, m, keyRight, keys("a")[0])
	m = press(t, m, keys("Read")...)
	m = press(t, m, keySave)
	if got := f.get(7); got.Date != "2026-12-30" || got.Priority != task.Medium {
		t.Errorf("added %+v", got)
	}
	has(t, screen(m), []string{"Wed 30/12/2026", "7 [ ]", "Read"}, nil)
}

func TestFormKeepsTheTextAfterAnError(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keys("a")...)
	m = press(t, m, keys("Buy milk")...)
	m = press(t, m, keyTab, keyTab, keyClear)
	m = press(t, m, keys("someday")...)
	m = press(t, m, keyTab)
	m = press(t, m, keys("25h")...)
	m = press(t, m, keySave)
	has(t, screen(m), []string{"Add task", "Buy milk", "someday", `invalid date "someday"`, "weekday", `invalid time "25h"`, "e.g. home work"}, []string{"Saved"})
	if found, _ := f.Search("milk", ""); len(found) != 0 {
		t.Fatal("the task with a bad date is in the database")
	}
	// The error leaves with the next save; shift+tab and up go back.
	m = press(t, m, keyClear, keyShiftTab, keyClear)
	m = press(t, m, keys("tomorrow")...)
	m = press(t, m, keyUp, keyUp)
	m = press(t, m, keys("!")...)
	m = press(t, m, keyDown)
	m = press(t, m, keys("now")...)
	m = press(t, m, keySave)
	has(t, screen(m), []string{"Saved"}, []string{"invalid"})
	if got := f.get(6); got.Title != "Buy milk!" || got.Description != "now" || got.Date != "2026-12-30" || got.Time != "" {
		t.Errorf("added %+v", got)
	}

	// The focus goes around, and a paste goes into the field.
	m = press(t, m, keys("a")[0], keyShiftTab)
	has(t, screen(m), []string{"❯ Repeat"}, nil)
	m = press(t, m, keyTab, tea.PasteMsg{Content: strings.Repeat("x", task.MaxTitle+1)}, keySave)
	has(t, screen(m), []string{"❯ Title", "title is too long", "xxxxxxxxxx"}, nil)
	m = press(t, m, keyEscape)
	has(t, screen(m), []string{"Today"}, []string{"Add task", "too long", "Saved"})
	if _, err := f.Get(7); err == nil {
		t.Error("a cancelled form added a task")
	}
}

func TestFormEditsATask(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keys("e")...)
	has(t, screen(m), []string{"Edit task #1", "❯ Title", "Pay rent", "Description", "Tags", "home money", "Repeat", "none"}, []string{"Date", "Priority"})
	m = press(t, m, keys(" now")...)
	m = press(t, m, keyTab)
	m = press(t, m, keys("To the landlord")...)
	m = press(t, m, keyTab, keyClear)
	m = press(t, m, keys("bills")...)
	m = press(t, m, keyTab, keyClear)
	m = press(t, m, keys("sometimes")...)
	m = press(t, m, keyEnter)
	has(t, screen(m), []string{"Edit task #1", "Pay rent now", "sometimes", "invalid repeat"}, nil)
	if got := f.get(1); got.Title != "Pay rent" {
		t.Errorf("a bad repeat rule saved the title %q", got.Title)
	}
	m = press(t, m, keyClear)
	m = press(t, m, keys("monthly")...)
	m = press(t, m, keyEnter)
	got := f.get(1)
	if got.Title != "Pay rent now" || got.Description != "To the landlord" || !slices.Equal(got.Tags, []string{"bills"}) || got.Repeat != "every month" {
		t.Errorf("edited %+v", got)
	}
	has(t, screen(m), []string{"Saved", "Pay rent now #bills (every month)"}, []string{"Edit task"})

	// A repeat rule that stays is not an error, and an empty title is.
	m = press(t, m, keys("e")[0], keyClear, keySave)
	has(t, screen(m), []string{"Edit task #1", "title is required", "every month"}, nil)
	m = press(t, m, keys("Rent")...)
	m = press(t, m, keySave)
	if got := f.get(1); got.Title != "Rent" || got.Repeat != "every month" || len(got.Events) != 2 {
		t.Errorf("edited %+v", got)
	}
	has(t, screen(m), []string{"Saved"}, nil)
}

func TestFormCommentsAndMovesATask(t *testing.T) {
	f, m := start(t)
	m = press(t, m, keyDown, keys("c")[0])
	has(t, screen(m), []string{"Comment on #2 Write report", "❯ Comment", "Date", "29/12/2026", "Time", "09:30", "Priority", "medium"}, []string{"Tags", "Repeat"})
	m = press(t, m, keySave)
	has(t, screen(m), []string{"Comment on #2", "nothing to change"}, nil)
	m = press(t, m, keys("No time today")...)
	m = press(t, m, keyEnter, keyClear)
	m = press(t, m, keys("friday")...)
	m = press(t, m, keyEnter, keyClear, keyEnter, keyClear)
	m = press(t, m, keys("high")...)
	m = press(t, m, keyEnter)
	got := f.get(2)
	if got.Date != "2027-01-01" || got.Time != "" || got.Priority != task.High || got.Moves != 1 {
		t.Errorf("moved %+v", got)
	}
	if event := got.Events[1]; event.Text != "No time today" || event.OldDate != "2026-12-29" || event.NewDate != "2027-01-01" || event.OldPriority != task.Medium {
		t.Errorf("event %+v", event)
	}
	has(t, screen(m), []string{"Saved", "Today"}, []string{"Write report"})

	// ctrl+u empties a field that starts with a value, as the help says.
	alone := dashboard(t, f, "comment", 2)
	has(t, screen(alone), []string{"ctrl+u clear field", "01/01/2027"}, nil)
	alone = press(t, alone, keyTab, keyClear)
	has(t, screen(alone), nil, []string{"01/01/2027"})
	alone = press(t, alone, keys("30/12/2026")...)
	send(t, alone, keySave)
	if got := f.get(2).Date; got != "2026-12-30" {
		t.Errorf("date after ctrl+u and a new date: %s", got)
	}

	// A comment alone keeps the values.
	m = press(t, m, keyUp, keys("c")[0])
	m = press(t, m, keys("Landlord called")...)
	m = press(t, m, keySave)
	if got := f.get(1); got.Events[1].Text != "Landlord called" || got.Date != "2026-12-28" || got.Priority != task.High {
		t.Errorf("commented %+v", got)
	}
}

func TestFormOpenedAloneLeavesTheProgram(t *testing.T) {
	f := setup(t)
	f.sample()
	m := dashboard(t, f, "add", 0)
	has(t, screen(m), []string{"Add task", "❯ Title"}, nil)
	if _, quit := send(t, m, keyEscape); !quit {
		t.Error("esc does not leave the program")
	}
	m = press(t, m, keySave)
	has(t, screen(m), []string{"title is required"}, nil)
	m = press(t, m, keys("Alone")...)
	if _, quit := send(t, m, keySave); !quit {
		t.Error("the save does not leave the program")
	}
	if got := f.get(6).Title; got != "Alone" {
		t.Errorf("added %q", got)
	}
	has(t, screen(dashboard(t, f, "edit", 2)), []string{"Edit task #2", "Write report"}, nil)
	has(t, screen(dashboard(t, f, "comment", 2)), []string{"Comment on #2 Write report"}, nil)
	if _, err := newModel(f.Store, "comment", 99); err == nil {
		t.Error("no error for a comment on an unknown task")
	}
}
