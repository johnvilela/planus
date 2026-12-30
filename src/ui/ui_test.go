package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"planus/src/task"
)

func TestViewOfTheDay(t *testing.T) {
	f := setup(t)
	f.sample()
	styled := View(f.view(task.Day, "2026-12-29"), task.Day)
	out := ansi.Strip(styled)
	if out == styled {
		t.Error("the view has no colour")
	}
	has(t, out, []string{
		"Tue 29/12/2026\n",
		"Overdue\n", "  1 [!] Mon 28/12/2026       high   Pay rent #home #money\n",
		"Today\n", "  2 [ ] 09:30 medium Write report #work\n", "  5 [-]       medium Old idea\n",
		"  3 [ ]       low    Gym (every week)",
	}, []string{"Call mom", "Nothing planned", "(none)"})
	if strings.Index(out, "Overdue") > strings.Index(out, "Today") {
		t.Errorf("overdue is not first:\n%s", out)
	}
	if strings.HasSuffix(out, "\n") {
		t.Errorf("the view ends with a line break:\n%q", out)
	}
}

func TestViewOfAnotherDayAndOfAnEmptyDay(t *testing.T) {
	f := setup(t)
	f.sample()
	out := ansi.Strip(View(f.view(task.Day, "2026-12-31"), task.Day))
	has(t, out, []string{"Thu 31/12/2026\n", "  4 [ ]       medium Call mom"}, []string{"Today", "Overdue", "Pay rent"})
	if strings.Count(out, "Thu 31/12/2026") != 2 {
		t.Errorf("the day has no section with its date:\n%s", out)
	}
	out = ansi.Strip(View(f.view(task.Day, "2026-12-30"), task.Day))
	if out != "Wed 30/12/2026\n\nNothing planned." {
		t.Errorf("empty day:\n%q", out)
	}
}

func TestViewOfTheWeekAndTheMonth(t *testing.T) {
	f := setup(t)
	f.sample()
	done := task.Done
	if _, err := f.Change(4, task.Change{Status: &done}); err != nil {
		t.Fatal(err)
	}
	out := ansi.Strip(View(f.view(task.Week, "2026-12-29"), task.Week))
	has(t, out, []string{
		"Mon 28/12/2026 - Sun 03/01/2027\n", "\nTue 29/12/2026 · today\n", "\nThu 31/12/2026\n", "  4 [x]       medium Call mom",
		"  1 [!]       high   Pay rent",
	}, []string{"Overdue", "Today", "Wed 30/12/2026", "[~]"})
	out = ansi.Strip(View(f.view(task.Month, "2027-01-10"), task.Month))
	has(t, out, []string{
		"January 2027\n", "\nTue 05/01/2027\n", "  3 [~]       low    Gym (every week)", "\nTue 26/01/2027\n",
	}, []string{"Overdue", "Pay rent", "December"})
}

func TestTaskShowsTheTimeline(t *testing.T) {
	f := setup(t)
	f.sample()
	date, clock, priority, done := "friday", "14:00", "high", task.Done
	for _, change := range []task.Change{
		{Text: "No time today", Date: &date, Priority: &priority},
		{Time: &clock},
		{Text: "Sent it", Status: &done},
	} {
		if _, err := f.Change(2, change); err != nil {
			t.Fatal(err)
		}
	}
	out := ansi.Strip(Task(f.get(2)))
	has(t, out, []string{
		"#2 Write report\n", "Status       done\n", "Date         Fri 01/01/2027 14:00\n", "Priority     high\n",
		"Tags         #work\n", "Repeat       none\n", "Description  The yearly one\n",
		"Timeline\n", "29/12/2026 10:00  Created\n", "29/12/2026 10:00  No time today\n",
		"date Tue 29/12/2026 -> Fri 01/01/2027\n", "priority medium -> high\n",
		"29/12/2026 10:00  Changed\n", "time 09:30 -> 14:00\n", "Sent it\n", "status open -> done",
	}, []string{"overdue", "date  ->", "status  ->", "time  ->"})
	// A creation shows no values, and a value that stays shows no line.
	if got := strings.Count(out, "->"); got != 4 {
		t.Errorf("%d changed values, want 4:\n%s", got, out)
	}

	out = ansi.Strip(Task(f.get(1)))
	has(t, out, []string{"#1 Pay rent\n", "Status       open, overdue\n", "Date         Mon 28/12/2026\n", "Tags         #home #money\n"}, []string{"Description"})
	clock = ""
	if _, err := f.Change(2, task.Change{Time: &clock, Status: ptr(task.Open)}); err != nil {
		t.Fatal(err)
	}
	has(t, ansi.Strip(Task(f.get(2))), []string{"time 14:00 -> none", "status done -> open"}, nil)
	has(t, ansi.Strip(Task(f.get(3))), []string{"Repeat       every week\n"}, []string{"Tags", "repeat"})

	// A change of the repeat rule has its line, and a creation has none.
	changed := task.Task{Events: []task.Event{
		{NewStatus: task.Open, NewRepeat: "every week"},
		{OldStatus: task.Open, NewStatus: task.Open, OldRepeat: "every week", NewRepeat: "every month"},
		{OldStatus: task.Open, NewStatus: task.Open, OldRepeat: "every month", NewRepeat: "every month"},
	}}
	out = ansi.Strip(Task(changed))
	has(t, out, []string{"repeat every week -> every month"}, nil)
	if got := strings.Count(out, "->"); got != 1 {
		t.Errorf("%d changed values, want 1:\n%s", got, out)
	}
}

func ptr(value string) *string { return &value }

func TestListShowsTheDates(t *testing.T) {
	f := setup(t)
	if out := ansi.Strip(List(nil)); out != "No tasks found." {
		t.Errorf("empty list: %q", out)
	}
	f.sample()
	found, err := f.Search("", "")
	if err != nil {
		t.Fatal(err)
	}
	out := ansi.Strip(List(found))
	has(t, out, []string{
		"  1 [!] Mon 28/12/2026       high   Pay rent #home #money\n",
		"  2 [ ] Tue 29/12/2026 09:30 medium Write report #work\n",
		"  4 [ ] Thu 31/12/2026       medium Call mom",
	}, []string{"No tasks"})
	if strings.Count(out, "\n") != 4 {
		t.Errorf("the list is not one line for each task:\n%s", out)
	}
}

func TestProgressOfTheSubtasks(t *testing.T) {
	f := setup(t)
	f.sample()
	if got := Subtasks(f.get(2)); got != "" {
		t.Errorf("Subtasks of a task without them = %q", got)
	}
	has(t, ansi.Strip(Task(f.get(2))), nil, []string{"Subtasks"})
	got, err := f.Store.Subtasks(2, task.Checklist{Add: []string{"Outline", "Draft", "Numbers", "Review", "Send"}, Done: nil})
	if err == nil {
		got, err = f.Store.Subtasks(2, task.Checklist{Done: []int{1, 3}})
	}
	if err != nil {
		t.Fatal(err)
	}
	has(t, ansi.Strip(View(f.view(task.Day, "2026-12-29"), task.Day)), []string{"  2 [ ] 09:30 medium Write report ██░░░ 2/5 #work\n", "medium Old idea\n"}, nil)
	section := "Subtasks ████████░░░░░░░░░░░░ 2/5\n   1 [x] Outline\n   2 [ ] Draft\n   3 [x] Numbers\n   4 [ ] Review\n   5 [ ] Send"
	if out := ansi.Strip(Subtasks(got)); out != section {
		t.Errorf("Subtasks:\n%s\nwant\n%s", out, section)
	}
	has(t, ansi.Strip(Task(got)), []string{"Description  The yearly one\n\n" + section + "\n\nTimeline"}, []string{"❯"})

	got, err = f.Store.Subtasks(2, task.Checklist{Done: []int{2, 4, 5}})
	if err != nil {
		t.Fatal(err)
	}
	has(t, ansi.Strip(Subtasks(got)), []string{"Subtasks ████████████████████ 5/5\n"}, []string{"░"})
}
