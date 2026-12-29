package ui

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"planus/src/task"
)

// form is the fields of a new task, of the texts of a task or of a
// comment that can also move the task. The store reads the values.
type form struct {
	kind   string
	id     uint
	title  string
	labels []string
	inputs []textinput.Model
	focus  int
	err    string
}

// newForm returns the form of a kind: "add", "edit" or "comment". date
// is the day of a new task, and id the task of the other kinds.
func newForm(store *task.Store, kind string, id uint, date string) (form, error) {
	f := form{kind: kind, id: id, title: "Add task"}
	// Each field has its label, its value and an example.
	fields := [][3]string{
		{"Title"}, {"Description"}, {"Date", date, "e.g. friday, tomorrow, 31/12/2026"}, {"Time", "", "e.g. 9:30"},
		{"Priority", "", "high, medium or low"}, {"Tags", "", "e.g. home work"}, {"Repeat", "", "e.g. weekly, 2 weeks, friday"},
	}
	if kind != "add" {
		t, err := store.Get(id)
		if err != nil {
			return f, err
		}
		if kind == "edit" {
			f.title = fmt.Sprintf("Edit task #%d", id)
			fields = [][3]string{{"Title", t.Title}, {"Description", t.Description}, {"Tags", strings.Join(t.Tags, " "), "e.g. home work"}, {"Repeat", t.Repeat}}
		} else {
			f.title = fmt.Sprintf("Comment on #%d %s", id, t.Title)
			fields = [][3]string{{"Comment", "", "why, or what happened"}, {"Date", inputDate(t.Date)}, {"Time", t.Time, "e.g. 9:30"}, {"Priority", t.Priority}}
		}
	}
	for _, field := range fields {
		input := textinput.New()
		input.Prompt, input.Placeholder = "", field[2]
		input.SetValue(field[1])
		f.labels, f.inputs = append(f.labels, field[0]), append(f.inputs, input)
	}
	f.inputs[0].Focus()
	return f, nil
}

// inputDate returns a YYYY-MM-DD date as the user types it.
func inputDate(date string) string { return day(date).Format("02/01/2006") }

// resize gives the fields the room of the window.
func (f *form) resize(width int) {
	for i := range f.inputs {
		f.inputs[i].SetWidth(max(8, width-17))
	}
}

// update handles a message. It returns "save" or "cancel" when the user
// leaves the form.
func (f *form) update(msg tea.Msg) (string, tea.Cmd) {
	step := 0
	if key, ok := msg.(tea.KeyPressMsg); ok {
		switch key.String() {
		case "esc":
			return "cancel", nil
		case "ctrl+s":
			return "save", nil
		case "enter":
			if f.focus == len(f.inputs)-1 {
				return "save", nil
			}
			step = 1
		case "tab", "down":
			step = 1
		case "shift+tab", "up":
			step = -1
		}
	}
	if step == 0 {
		var cmd tea.Cmd
		f.inputs[f.focus], cmd = f.inputs[f.focus].Update(msg)
		return "", cmd
	}
	f.inputs[f.focus].Blur()
	f.focus = (f.focus + step + len(f.inputs)) % len(f.inputs)
	return "", f.inputs[f.focus].Focus()
}

// save writes the form to the store.
func (f form) save(store *task.Store) error {
	value := func(i int) string { return f.inputs[i].Value() }
	tags := func(i int) []string { return strings.Fields(strings.ReplaceAll(value(i), ",", " ")) }
	switch f.kind {
	case "add":
		_, err := store.Add(task.Task{
			Title: value(0), Description: value(1), Date: value(2), Time: value(3), Priority: value(4), Tags: tags(5), Repeat: value(6),
		}, "")
		return err
	case "edit":
		// A bad rule must not save the texts.
		if _, _, err := task.ParseEvery(value(3)); err != nil {
			return err
		}
		if _, err := store.Edit(f.id, value(0), value(1), tags(2)); err != nil {
			return err
		}
		if _, err := store.Repeat(f.id, value(3)); !errors.Is(err, task.ErrNoChange) {
			return err
		}
		return nil
	}
	date, clock, priority := value(1), value(2), value(3)
	_, err := store.Change(f.id, task.Change{Text: value(0), Date: &date, Time: &clock, Priority: &priority})
	return err
}

// view returns the lines of the form, with its error in the width of
// the window, and the line of its field.
func (f form) view(width int) (lines []string, at int) {
	lines = []string{styleTitle.Render(f.title), ""}
	for i, input := range f.inputs {
		label := styleDim.Render(fmt.Sprintf("  %-13s", f.labels[i]))
		if i == f.focus {
			label, at = styleAccent.Render(fmt.Sprintf("❯ %-13s", f.labels[i])), len(lines)
		}
		lines = append(lines, label+input.View())
	}
	if f.err != "" {
		lines = append(lines, "")
		for _, line := range strings.Split(f.err, "\n") {
			lines = append(lines, strings.Split(styleError.Width(width).Render("✗ "+line), "\n")...)
		}
	}
	return lines, at
}
