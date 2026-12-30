package main

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"planus/src/task"
	"planus/src/ui"
)

// long returns a YYYY-MM-DD date as 'Fri 01/01/2027'.
func long(date string) string { return task.Format(date, "Mon 02/01/2006") }

// view shows the day, the week or the month that has the date.
func view(std streams, store *task.Store, unit, date string) error {
	date, err := task.ParseDate(cmp.Or(date, "today"), store.Today())
	if err != nil {
		return err
	}
	period, err := store.View(task.Range(unit, date))
	if err != nil {
		return err
	}
	return write(std, ui.View(period, unit))
}

func add(std streams, store *task.Store, words []string, flags map[string]string) error {
	title := strings.Join(words, " ")
	switch {
	case title == "" && len(flags) == 0 && std.interactive:
		return ui.Run(store, std.stdin, std.terminal, "add", 0)
	case title == "":
		return usageError("give a title")
	}
	t, err := store.Add(task.Task{
		Title: title, Description: flags["desc"], Date: flags["date"], Time: flags["time"],
		Priority: flags["priority"], Tags: []string{flags["tags"]}, Repeat: flags["every"],
	}, "")
	if err != nil {
		return err
	}
	line := fmt.Sprintf("Task %d created: %s, %s", t.ID, strings.TrimSpace(long(t.Date)+" "+t.Time), t.Priority)
	if t.Series != nil {
		line += ", " + t.Repeat
	}
	return write(std, line)
}

// statuses has the status that a command gives to a task and the word
// that tells it.
var statuses = map[string][2]string{
	"done":   {task.Done, "done"},
	"cancel": {task.Cancelled, "cancelled"},
	"reopen": {task.Open, "reopened"},
}

// value returns the value of a flag, or nil for a flag that was not given.
func value(flags map[string]string, name string) *string {
	if text, given := flags[name]; given {
		return &text
	}
	return nil
}

// sub changes the subtasks of a task, when a title or a flag is given,
// and shows them.
func sub(std streams, store *task.Store, t task.Task, title string, flags map[string]string) error {
	if title != "" || len(flags) > 0 {
		var c task.Checklist
		if title != "" {
			c.Add = []string{title}
		}
		for name, numbers := range map[string]*[]int{"done": &c.Done, "undo": &c.Undone, "remove": &c.Remove} {
			for _, word := range strings.FieldsFunc(flags[name], func(r rune) bool { return r == ',' || r == ' ' }) {
				number, err := strconv.Atoi(word)
				if err != nil {
					return usageError("--" + name + " needs subtask numbers: " + word)
				}
				*numbers = append(*numbers, number)
			}
		}
		var err error
		if t, err = store.Subtasks(t.ID, c); err != nil {
			return err
		}
	}
	return write(std, fmt.Sprintf("#%d %s\n%s", t.ID, t.Title, cmp.Or(ui.Subtasks(t), "No subtasks.")))
}

// change runs the commands on one task: show, sub, delete, edit,
// comment, done, cancel and reopen.
func change(std streams, store *task.Store, name string, words []string, flags map[string]string) error {
	if len(words) == 0 {
		return usageError("give a task id")
	}
	number, err := strconv.ParseUint(words[0], 10, 0)
	if err != nil {
		return usageError("invalid task id: " + words[0])
	}
	id, text := uint(number), strings.Join(words[1:], " ")
	old, err := store.Get(id)
	if err != nil {
		return err
	}
	status, closes := statuses[name]
	switch {
	case name == "show":
		return write(std, ui.Task(old))
	case name == "sub":
		return sub(std, store, old, text, flags)
	case name == "delete" && flags["yes"] != "true":
		return usageError("add --yes to delete the task and its timeline")
	case name == "delete":
		if err := store.Delete(id); err != nil {
			return err
		}
		line := fmt.Sprintf("Task %d deleted.", id)
		if old.Current() {
			line += " Its repeat ended: no next occurrence comes."
		}
		return write(std, line)
	case !closes && text == "" && len(flags) == 0 && std.interactive:
		return ui.Run(store, std.stdin, std.terminal, name, id)
	case name == "edit" && len(flags) == 0:
		return usageError("nothing to change: give a flag")
	case !closes && text == "" && len(flags) == 0:
		return usageError("nothing to change: give a text or a flag")
	}

	if flags["time"] == "none" {
		flags["time"] = ""
	}
	update := task.Update{
		Change: task.Change{Text: text, Date: value(flags, "date"), Time: value(flags, "time"), Priority: value(flags, "priority")},
		Title:  value(flags, "title"), Description: value(flags, "desc"), Repeat: value(flags, "every"),
	}
	if tags, given := flags["tags"]; given {
		update.Tags = []string{tags}
	}
	if closes {
		update.Status = &status[0]
	}
	said := "comment added"
	if flags["reason"] == "true" {
		// The text is the reason of the last move, not a new comment.
		update.Text, update.MoveReason, said = "", text, "reason recorded"
	}
	t, err := store.Update(id, update)
	if err != nil {
		return err
	}
	if closes {
		line := fmt.Sprintf("Task %d %s.", id, status[1])
		if t.Next != nil {
			line += fmt.Sprintf(" Next: task %d on %s.", t.Next.ID, long(t.Next.Date))
		}
		return write(std, line)
	}
	var parts []string
	if text != "" {
		parts = append(parts, said)
	}
	for _, field := range [][3]string{
		{"title", old.Title, t.Title},
		{"description", old.Description, t.Description},
		{"tags", strings.Join(old.Tags, " "), strings.Join(t.Tags, " ")},
		{"date", long(old.Date), long(t.Date)},
		{"time", old.Time, t.Time},
		{"priority", old.Priority, t.Priority},
	} {
		if field[1] != field[2] {
			parts = append(parts, fmt.Sprintf("%s %s -> %s", field[0], cmp.Or(field[1], "none"), cmp.Or(field[2], "none")))
		}
	}
	// The new events tell a change of the rule: another weekday is one.
	for _, event := range t.Events[len(old.Events):] {
		if event.OldRepeat != event.NewRepeat {
			parts = append(parts, "repeat "+event.OldRepeat+" -> "+event.NewRepeat)
		}
	}
	return write(std, fmt.Sprintf("Task %d: %s", id, cmp.Or(strings.Join(parts, ", "), "nothing changed")))
}
