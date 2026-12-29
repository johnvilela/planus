package main

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
	"time"

	"planus/src/task"
	"planus/src/ui"
)

// long returns a YYYY-MM-DD date as 'Fri 01/01/2027'.
func long(date string) string {
	day, _ := time.Parse(time.DateOnly, date)
	return day.Format("Mon 02/01/2006")
}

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
	date, given := flags["date"]
	if !given {
		date = "today"
		// A weekday rule starts on its first such day from today: that
		// is the first one after yesterday.
		yesterday, _ := task.ParseDate("yesterday", store.Today())
		if first, err := task.ParseDate(flags["every"], yesterday); err == nil {
			date = first
		}
	}
	t, err := store.Add(task.Task{
		Title: title, Description: flags["desc"], Date: date, Time: flags["time"],
		Priority: flags["priority"], Tags: strings.Fields(flags["tags"]), Repeat: flags["every"],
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

// change runs the commands on one task: show, delete, edit, comment,
// done, cancel and reopen.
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
	case name == "delete" && flags["yes"] != "true":
		return usageError("add --yes to delete the task and its timeline")
	case name == "delete":
		if err := store.Delete(id); err != nil {
			return err
		}
		return write(std, fmt.Sprintf("Task %d deleted.", id))
	case !closes && text == "" && len(flags) == 0 && std.interactive:
		return ui.Run(store, std.stdin, std.terminal, name, id)
	case name == "edit" && len(flags) == 0:
		return usageError("nothing to change: give a flag")
	case !closes && text == "" && len(flags) == 0:
		return usageError("nothing to change: give a text or a flag")
	}

	// shortcut: the three writes are not one transaction, so a failure of
	// a later one keeps the earlier ones. Give the store one call for all
	// when that hurts.
	if flags["time"] == "none" {
		flags["time"] = ""
	}
	values := task.Change{Text: text, Date: value(flags, "date"), Time: value(flags, "time"), Priority: value(flags, "priority")}
	if closes {
		values.Status = &status[0]
	}
	t := old
	if values != (task.Change{}) {
		if t, err = store.Change(id, values); err != nil {
			return err
		}
	}
	if rule, given := flags["every"]; given {
		if t, err = store.Repeat(id, rule); err != nil {
			return err
		}
	}
	title, description, tags := value(flags, "title"), value(flags, "desc"), value(flags, "tags")
	if title != nil || description != nil || tags != nil {
		current := strings.Join(old.Tags, " ")
		if t, err = store.Edit(id, *cmp.Or(title, &old.Title), *cmp.Or(description, &old.Description), strings.Fields(*cmp.Or(tags, &current))); err != nil {
			return err
		}
	}
	if closes {
		line := fmt.Sprintf("Task %d %s.", id, status[1])
		// Closing a task that repeats creates its next occurrence.
		for _, other := range cmp.Or(t.Series, &task.Series{}).Tasks {
			if other.Status == task.Open && other.Slot > t.Slot {
				line += fmt.Sprintf(" Next: task %d on %s.", other.ID, long(other.Date))
			}
		}
		return write(std, line)
	}
	var parts []string
	if text != "" {
		parts = append(parts, "comment added")
	}
	for _, field := range [][3]string{
		{"title", old.Title, t.Title},
		{"description", old.Description, t.Description},
		{"tags", strings.Join(old.Tags, " "), strings.Join(t.Tags, " ")},
		{"date", long(old.Date), long(t.Date)},
		{"time", old.Time, t.Time},
		{"priority", old.Priority, t.Priority},
		{"repeat", old.Repeat, t.Repeat},
	} {
		if field[1] != field[2] {
			parts = append(parts, fmt.Sprintf("%s %s -> %s", field[0], cmp.Or(field[1], "none"), cmp.Or(field[2], "none")))
		}
	}
	return write(std, fmt.Sprintf("Task %d: %s", id, cmp.Or(strings.Join(parts, ", "), "nothing changed")))
}
