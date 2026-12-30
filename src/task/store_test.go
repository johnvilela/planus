package task

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"planus/src/storage"

	"gorm.io/gorm"
)

// fixture is a store on a new database, with a clock the test moves.
type fixture struct {
	*Store
	t   *testing.T
	db  *gorm.DB
	now time.Time
}

// setup starts on the Tuesday 2026-12-29 at 10:00, local time.
func setup(t *testing.T) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "planus.db")
	if _, err := storage.Init(path, Models()...); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, db: db}
	f.on(today)
	f.Store = New(db, func() time.Time { return f.now })
	return f
}

// on moves the clock to 10:00 of a day.
func (f *fixture) on(date string) {
	f.now = time.Date(day(date).Year(), day(date).Month(), day(date).Day(), 10, 0, 0, 0, time.Local)
}

func (f *fixture) add(task Task) Task {
	f.t.Helper()
	added, err := f.Add(task, "")
	if err != nil {
		f.t.Fatalf("Add(%+v): %v", task, err)
	}
	return added
}

func (f *fixture) change(id uint, change Change) Task {
	f.t.Helper()
	changed, err := f.Change(id, change)
	if err != nil {
		f.t.Fatalf("Change(%d, %+v): %v", id, change, err)
	}
	return changed
}

func (f *fixture) get(id uint) Task {
	f.t.Helper()
	got, err := f.Get(id)
	if err != nil {
		f.t.Fatalf("Get(%d): %v", id, err)
	}
	return got
}

// count returns the number of rows of a model.
func (f *fixture) count(model any) int64 {
	f.t.Helper()
	var count int64
	if err := f.db.Model(model).Count(&count).Error; err != nil {
		f.t.Fatal(err)
	}
	return count
}

// breakWrites makes every INSERT, UPDATE or DELETE on a table fail, and
// returns the function that repairs it.
func (f *fixture) breakWrites(operation, table string) func() {
	f.t.Helper()
	if err := f.db.Exec(fmt.Sprintf("CREATE TRIGGER broken BEFORE %s ON %s BEGIN SELECT RAISE(ABORT, 'broken'); END", operation, table)).Error; err != nil {
		f.t.Fatal(err)
	}
	return func() {
		f.t.Helper()
		if err := f.db.Exec("DROP TRIGGER broken").Error; err != nil {
			f.t.Fatal(err)
		}
	}
}

func ptr(text string) *string { return &text }

// rows returns the tasks of the database as "date/slot status" texts,
// in the order of their ids.
func (f *fixture) rows() []string {
	f.t.Helper()
	var tasks []Task
	if err := f.db.Order("id").Find(&tasks).Error; err != nil {
		f.t.Fatal(err)
	}
	var rows []string
	for _, task := range tasks {
		rows = append(rows, task.Date+"/"+task.Slot+" "+task.Status)
	}
	return rows
}

func equal(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestAdd(t *testing.T) {
	f := setup(t)
	added, err := f.Add(Task{Title: "  Buy milk ", Description: " two liters ", Date: "tomorrow", Time: "9:30", Tags: []string{"#Home", "home", " Shop"}}, " asked by Ana ")
	if err != nil {
		t.Fatal(err)
	}
	if added.ID == 0 || added.Title != "Buy milk" || added.Description != "two liters" || added.Date != "2026-12-30" || added.Time != "09:30" ||
		added.Priority != Medium || added.Status != Open || added.Repeat != "none" || added.SeriesID != nil || added.Overdue || added.Projected || added.Moves != 0 {
		t.Fatalf("added = %+v", added)
	}
	equal(t, "tags", added.Tags, []string{"home", "shop"})
	if len(added.Events) != 1 {
		t.Fatalf("events = %+v, want the creation", added.Events)
	}
	want := Event{ID: added.Events[0].ID, TaskID: added.ID, At: f.now.UTC(), Text: "asked by Ana", NewDate: "2026-12-30", NewTime: "09:30", NewPriority: Medium, NewStatus: Open}
	if got := added.Events[0]; !got.At.Equal(want.At) || got.At.Format(time.RFC3339) != want.At.Format(time.RFC3339) {
		t.Fatalf("event at %v, want %v in UTC", got.At, want.At)
	} else if got.At = want.At; got != want {
		t.Fatalf("event = %+v, want %+v", got, want)
	}
	if f.count(&Tag{}) != 2 {
		t.Fatalf("tag rows = %d, want 2", f.count(&Tag{}))
	}

	// Add reads only what the user gives: no id, status or series.
	series := uint(7)
	second := f.add(Task{ID: added.ID, Title: "Other", Date: today, Priority: "HIGH", Status: Done, SeriesID: &series, Slot: "2020-01-01", Events: []Event{{Text: "old"}}})
	if second.ID == added.ID || second.Status != Open || second.Priority != High || second.SeriesID != nil || second.Slot != "" || len(second.Events) != 1 || second.Events[0].Text != "" {
		t.Fatalf("second = %+v", second)
	}

	// No date is today.
	if got := f.add(Task{Title: "No date", Date: " "}); got.Date != today {
		t.Fatalf("without a date = %+v, want today", got)
	}

	// The limits count characters, not bytes.
	if _, err := f.Add(Task{Title: strings.Repeat("é", MaxTitle), Description: strings.Repeat("é", MaxDescription), Date: today}, strings.Repeat("é", MaxText)); err != nil {
		t.Fatalf("texts at the limit: %v", err)
	}
	before := f.count(&Task{})
	for name, test := range map[string]struct {
		task Task
		text string
		want string
	}{
		"no title":         {Task{Title: " ", Date: today}, "", "title is required"},
		"long title":       {Task{Title: strings.Repeat("a", MaxTitle+1), Date: today}, "", "title is too long"},
		"long description": {Task{Title: "a", Description: strings.Repeat("a", MaxDescription+1), Date: today}, "", "description is too long"},
		"bad date":         {Task{Title: "a", Date: "31/02/2027"}, "", "invalid date"},
		"bad time":         {Task{Title: "a", Date: today, Time: "25:00"}, "", "invalid time"},
		"bad priority":     {Task{Title: "a", Date: today, Priority: "urgent"}, "", "invalid priority"},
		"bad repeat":       {Task{Title: "a", Date: today, Repeat: "sometimes"}, "", "invalid repeat"},
		"long text":        {Task{Title: "a", Date: today}, strings.Repeat("a", MaxText+1), "text is too long"},
	} {
		if _, err := f.Add(test.task, test.text); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: error = %v, want %q", name, err, test.want)
		}
	}
	// All the problems come in one error.
	if _, err := f.Add(Task{Title: "a", Date: "x", Time: "y", Priority: "z"}, ""); err == nil ||
		!strings.Contains(err.Error(), "invalid date") || !strings.Contains(err.Error(), "invalid time") || !strings.Contains(err.Error(), "invalid priority") {
		t.Errorf("error = %v, want the three problems", err)
	}
	if after := f.count(&Task{}); after != before {
		t.Fatalf("tasks = %d after the invalid ones, want %d", after, before)
	}
}

func TestAddRollsBack(t *testing.T) {
	for _, table := range []string{"series", "tasks", "tags", "events"} {
		f := setup(t)
		f.breakWrites("INSERT", table)
		if _, err := f.Add(Task{Title: "a", Date: today, Repeat: "week", Tags: []string{"x"}}, ""); err == nil {
			t.Errorf("Add gave no error when %s is broken", table)
		}
		for _, model := range Models() {
			if count := f.count(model); count != 0 {
				t.Errorf("%s broken: %d rows of %T stay", table, count, model)
			}
		}
	}
}

func TestChange(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Report", Date: today, Tags: []string{"work"}}).ID

	// A comment changes no value.
	f.now = f.now.Add(time.Hour)
	got := f.change(id, Change{Text: " waiting for the numbers "})
	if len(got.Events) != 2 {
		t.Fatalf("events = %+v, want 2", got.Events)
	}
	want := Event{ID: got.Events[1].ID, TaskID: id, Text: "waiting for the numbers",
		OldDate: today, NewDate: today, OldPriority: Medium, NewPriority: Medium, OldStatus: Open, NewStatus: Open}
	if event := got.Events[1]; !event.At.Equal(f.now) {
		t.Fatalf("event at %v, want %v", event.At, f.now)
	} else if event.At = want.At; event != want {
		t.Fatalf("event = %+v, want %+v", event, want)
	}

	// A move with a reason is one event with the old and new values.
	got = f.change(id, Change{Text: "no time today", Date: ptr("friday"), Time: ptr("14:00"), Priority: ptr("high")})
	if got.Date != "2027-01-01" || got.Time != "14:00" || got.Priority != High || got.Status != Open || got.Moves != 1 || len(got.Events) != 3 {
		t.Fatalf("moved = %+v", got)
	}
	want = Event{ID: got.Events[2].ID, TaskID: id, Text: "no time today",
		OldDate: today, NewDate: "2027-01-01", NewTime: "14:00", OldPriority: Medium, NewPriority: High, OldStatus: Open, NewStatus: Open}
	if event := got.Events[2]; !event.Moved() || got.Events[1].Moved() || got.Events[0].Moved() {
		t.Fatalf("Moved is wrong in %+v", got.Events)
	} else if event.At = want.At; event != want {
		t.Fatalf("event = %+v, want %+v", event, want)
	}

	// A reason is optional, and the time can go away.
	got = f.change(id, Change{Time: ptr("")})
	if got.Time != "" || len(got.Events) != 4 || got.Events[3].Text != "" || got.Events[3].OldTime != "14:00" || got.Events[3].NewTime != "" || got.Moves != 1 {
		t.Fatalf("without time = %+v", got)
	}

	// No text and no changed value: an error, and no event.
	for name, change := range map[string]Change{
		"empty":       {},
		"blank text":  {Text: "  "},
		"same values": {Date: ptr("2027-01-01"), Time: ptr(""), Priority: ptr("HIGH"), Status: ptr(Open)},
	} {
		if _, err := f.Change(id, change); !errors.Is(err, ErrNoChange) {
			t.Errorf("%s: error = %v, want ErrNoChange", name, err)
		}
	}
	for name, change := range map[string]Change{
		"bad date":     {Date: ptr("someday")},
		"bad time":     {Time: ptr("noon")},
		"bad priority": {Priority: ptr("urgent")},
		"bad status":   {Status: ptr("finished")},
		"long text":    {Text: strings.Repeat("a", MaxText+1)},
	} {
		if _, err := f.Change(id, change); err == nil || errors.Is(err, ErrNoChange) {
			t.Errorf("%s: error = %v, want a validation error", name, err)
		}
	}
	if _, err := f.Change(id+99, Change{Text: "x"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing task: error = %v, want ErrNotFound", err)
	}
	if got := f.get(id); len(got.Events) != 4 {
		t.Fatalf("events = %d after the refused changes, want 4", len(got.Events))
	}

	// Done and cancelled tasks take comments, but they move only after a
	// reopen.
	for _, status := range []string{Done, Cancelled} {
		got = f.change(id, Change{Status: ptr(status), Text: "closed"})
		last := got.Events[len(got.Events)-1]
		if got.Status != status || last.OldStatus != Open || last.NewStatus != status {
			t.Fatalf("%s = %+v", status, got)
		}
		events := len(got.Events)
		if got = f.change(id, Change{Text: "a comment"}); len(got.Events) != events+1 || got.Status != status {
			t.Fatalf("comment on a %s task = %+v", status, got)
		}
		for name, change := range map[string]Change{
			"date":     {Date: ptr("tomorrow")},
			"time":     {Time: ptr("8:00"), Text: "x"},
			"priority": {Priority: ptr(Low)},
		} {
			if _, err := f.Change(id, change); err == nil || !strings.Contains(err.Error(), "reopen") {
				t.Errorf("%s of a %s task: error = %v, want one about the reopen", name, status, err)
			}
		}
		if got = f.get(id); len(got.Events) != events+1 || got.Date != "2027-01-01" || got.Priority != High {
			t.Fatalf("%s task after the refused changes = %+v", status, got)
		}
		// A reopen can move the task in the same change.
		got = f.change(id, Change{Status: ptr(Open), Date: ptr("2027-01-01"), Priority: ptr(High)})
		if got.Status != Open {
			t.Fatalf("reopened = %+v", got)
		}
	}
	got = f.change(id, Change{Status: ptr(Done)})
	got = f.change(id, Change{Status: ptr(Open), Date: ptr("2027-01-02")})
	if got.Status != Open || got.Date != "2027-01-02" || got.Moves != 2 {
		t.Fatalf("reopened and moved = %+v", got)
	}
	// A task can move and close in one change.
	if got = f.change(id, Change{Status: ptr(Done), Date: ptr("2027-01-03")}); got.Status != Done || got.Date != "2027-01-03" {
		t.Fatalf("moved and done = %+v", got)
	}
}

func TestChangeRollsBack(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Report", Date: today}).ID

	// The event is the second write: the task keeps its date.
	repair := f.breakWrites("INSERT", "events")
	if _, err := f.Change(id, Change{Date: ptr("tomorrow"), Text: "later"}); err == nil {
		t.Fatal("Change gave no error when the event fails")
	}
	repair()
	if got := f.get(id); got.Date != today || len(got.Events) != 1 {
		t.Fatalf("after the failed event = %+v, want no change", got)
	}

	// The task is the first write: no event stays.
	repair = f.breakWrites("UPDATE", "tasks")
	if _, err := f.Change(id, Change{Date: ptr("tomorrow"), Text: "later"}); err == nil {
		t.Fatal("Change gave no error when the task fails")
	}
	repair()
	if got := f.get(id); got.Date != today || len(got.Events) != 1 {
		t.Fatalf("after the failed update = %+v, want no change", got)
	}

	// The next occurrence is the last write: the task stays open.
	id = f.add(Task{Title: "Weekly", Date: today, Repeat: "week"}).ID
	repair = f.breakWrites("INSERT", "tasks")
	if _, err := f.Change(id, Change{Status: ptr(Done)}); err == nil {
		t.Fatal("Change gave no error when the next occurrence fails")
	}
	repair()
	if got := f.get(id); got.Status != Open || len(got.Events) != 1 || f.count(&Task{}) != 2 {
		t.Fatalf("after the failed occurrence = %+v, want no change", got)
	}
}

func TestRepeat(t *testing.T) {
	type step struct {
		// on is the day of the step. move is the new date, if any, and
		// status the new status, if any.
		on, move, status string
	}
	for name, test := range map[string]struct {
		start, rule string
		steps       []step
		want        []string
	}{
		"moved to Friday and done there": {"2026-12-28", "week",
			[]step{{on: "2026-12-28", move: "2027-01-01"}, {on: "2027-01-01", status: Done}},
			[]string{"2027-01-01/2026-12-28 done", "2027-01-04/2027-01-04 open"}},
		"moved onto the next slot absorbs it": {"2026-12-28", "week",
			[]step{{on: "2026-12-28", move: "2027-01-04"}, {on: "2027-01-04", status: Done}},
			[]string{"2027-01-04/2026-12-28 done", "2027-01-11/2027-01-11 open"}},
		"moved and done in one change": {"2026-12-28", "week",
			[]step{{on: "2026-12-28", move: "2027-01-05", status: Done}},
			[]string{"2027-01-05/2026-12-28 done", "2027-01-11/2027-01-11 open"}},
		"done early": {"2027-01-04", "monday",
			[]step{{on: "2026-12-29", status: Done}},
			[]string{"2027-01-04/2027-01-04 done", "2027-01-11/2027-01-11 open"}},
		"done on its day": {"2026-12-29", "day",
			[]step{{on: "2026-12-29", status: Done}},
			[]string{"2026-12-29/2026-12-29 done", "2026-12-30/2026-12-30 open"}},
		"overdue daily closed today gives today, one time": {"2026-12-20", "day",
			[]step{{on: "2026-12-29", status: Done}, {on: "2026-12-29", status: Open}, {on: "2026-12-29", status: Done}},
			[]string{"2026-12-20/2026-12-20 done", "2026-12-29/2026-12-29 open"}},
		"overdue weekly closed late skips the lost slots": {"2026-12-07", "week",
			[]step{{on: "2026-12-29", status: Cancelled}},
			[]string{"2026-12-07/2026-12-07 cancelled", "2027-01-04/2027-01-04 open"}},
		"cancelled, reopened, done": {"2026-12-29", "week",
			[]step{{on: "2026-12-29", status: Cancelled}, {on: "2026-12-30", status: Open}, {on: "2026-12-30", status: Done}},
			[]string{"2026-12-29/2026-12-29 done", "2027-01-05/2027-01-05 open"}},
		"monthly on the 31st through February": {"2027-01-31", "month",
			[]step{{on: "2027-01-31", status: Done}, {on: "2027-02-28", status: Done}, {on: "2027-03-31", status: Done}},
			[]string{"2027-01-31/2027-01-31 done", "2027-02-28/2027-02-28 done", "2027-03-31/2027-03-31 done", "2027-04-30/2027-04-30 open"}},
		"yearly on the leap day": {"2028-02-29", "year",
			[]step{{on: "2028-02-29", status: Done}, {on: "2029-02-28", status: Done}, {on: "2030-02-28", status: Done}, {on: "2031-02-28", status: Done}},
			[]string{"2028-02-29/2028-02-29 done", "2029-02-28/2029-02-28 done", "2030-02-28/2030-02-28 done", "2031-02-28/2031-02-28 done", "2032-02-29/2032-02-29 open"}},
		"every 2 weeks": {"2026-12-28", "2 weeks",
			[]step{{on: "2026-12-29", status: Done}, {on: "2027-01-11", status: Done}},
			[]string{"2026-12-28/2026-12-28 done", "2027-01-11/2027-01-11 done", "2027-01-25/2027-01-25 open"}},
		"every 3 days, closed between slots": {"2026-12-28", "3 days",
			[]step{{on: "2027-01-01", status: Done}},
			[]string{"2026-12-28/2026-12-28 done", "2027-01-03/2027-01-03 open"}},
		"a move of the next one keeps its slot": {"2026-12-28", "week",
			[]step{{on: "2026-12-28", status: Done}, {on: "2026-12-29", move: "2027-01-06"}, {on: "2027-01-06", status: Done}},
			[]string{"2026-12-28/2026-12-28 done", "2027-01-06/2027-01-04 done", "2027-01-11/2027-01-11 open"}},
	} {
		f := setup(t)
		f.on(test.steps[0].on)
		current := f.add(Task{Title: "Repeating", Date: test.start, Repeat: test.rule}).ID
		for _, step := range test.steps {
			f.on(step.on)
			change := Change{}
			if step.move != "" {
				change.Date = &step.move
			}
			if step.status != "" {
				change.Status = &step.status
			}
			// A reopen is for the task before the current one. After a
			// close, the task with the highest id is the current one.
			if step.status == Open {
				current--
			}
			f.change(current, change)
			if step.status == Done || step.status == Cancelled {
				current = uint(f.count(&Task{}))
			}
		}
		if got := f.rows(); !slices.Equal(got, test.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, test.want)
		}
	}
}

func TestNextOccurrence(t *testing.T) {
	f := setup(t)
	first := f.add(Task{Title: "Gym", Description: "legs", Date: today, Time: "7:00", Priority: Low, Repeat: "week", Tags: []string{"health"}})
	if first.Repeat != "every week" || first.Slot != today || first.SeriesID == nil {
		t.Fatalf("first = %+v", first)
	}
	// A move, another priority and an edit change only this task; the
	// next one copies the texts and takes the time and the priority of
	// the series.
	f.change(first.ID, Change{Date: ptr("tomorrow"), Time: ptr("19:00"), Priority: ptr(High)})
	if _, err := f.Edit(first.ID, "Gym at home", "arms", []string{"health", "home"}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Hour)
	f.change(first.ID, Change{Status: ptr(Done), Text: "done at night"})
	next := f.get(first.ID + 1)
	if next.Title != "Gym at home" || next.Description != "arms" || next.Date != "2027-01-05" || next.Slot != "2027-01-05" || next.Time != "07:00" ||
		next.Priority != Low || next.Status != Open || next.Repeat != "every week" || *next.SeriesID != *first.SeriesID || next.Moves != 0 {
		t.Fatalf("next = %+v", next)
	}
	equal(t, "tags of the next one", next.Tags, []string{"health", "home"})
	if len(next.Events) != 1 || !next.Events[0].At.Equal(f.now) || next.Events[0].NewDate != "2027-01-05" || next.Events[0].OldDate != "" || next.Events[0].Text != "" {
		t.Fatalf("events of the next one = %+v, want its creation", next.Events)
	}
	if closed := f.get(first.ID); closed.Slot != today || closed.Date != "2026-12-30" || closed.Repeat != "every week" {
		t.Fatalf("closed = %+v", closed)
	}

	// Done, reopen, done again: no second next one. A comment on the
	// closed task creates nothing.
	f.change(first.ID, Change{Status: ptr(Open)})
	f.change(first.ID, Change{Status: ptr(Cancelled)})
	f.change(first.ID, Change{Text: "a comment"})
	if count := f.count(&Task{}); count != 2 {
		t.Fatalf("tasks = %d, want 2", count)
	}
	// The same slot twice in one series is not possible.
	if err := f.db.Create(&Task{Title: "copy", SeriesID: next.SeriesID, Slot: next.Slot}).Error; err == nil {
		t.Fatal("the database took the slot of a series twice")
	}
}

func TestSetRepeat(t *testing.T) {
	f := setup(t)
	f.on("2026-12-28")
	id := f.add(Task{Title: "Review", Date: "2026-12-28", Time: "8:00"}).ID

	// A task without a series gets one from its date.
	got, err := f.Repeat(id, "weekly")
	if err != nil {
		t.Fatal(err)
	}
	last := got.Events[len(got.Events)-1]
	if got.Repeat != "every week" || got.Slot != "2026-12-28" || len(got.Events) != 2 || last.Text != "" || last.OldRepeat != "none" || last.NewRepeat != "every week" ||
		last.OldDate != "2026-12-28" || last.NewDate != "2026-12-28" || last.OldTime != "08:00" || last.NewStatus != Open || got.Moves != 0 {
		t.Fatalf("with a rule = %+v", got)
	}
	for name, rule := range map[string]string{"the same rule": "week", "the same rule in other words": "every 1 week"} {
		if _, err := f.Repeat(id, rule); !errors.Is(err, ErrNoChange) {
			t.Errorf("%s: error = %v, want ErrNoChange", name, err)
		}
	}
	if _, err := f.Repeat(id, "sometimes"); err == nil || errors.Is(err, ErrNoChange) {
		t.Errorf("bad rule: error = %v, want a validation error", err)
	}
	if _, err := f.Repeat(id+99, "week"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing task: error = %v, want ErrNotFound", err)
	}

	// A new rule counts from the slot of the task, not from its date,
	// and the next ones take the time and the priority it has now.
	f.change(id, Change{Date: ptr("2027-01-01"), Time: ptr("9:00"), Priority: ptr(High)})
	if got, err = f.Repeat(id, "2 weeks"); err != nil {
		t.Fatal(err)
	}
	if last = got.Events[len(got.Events)-1]; got.Repeat != "every 2 weeks" || last.Text != "" || last.OldRepeat != "every week" || last.NewRepeat != "every 2 weeks" || got.Slot != "2026-12-28" || f.count(&Series{}) != 1 {
		t.Fatalf("with another rule = %+v", got)
	}
	f.on("2027-01-01")
	f.change(id, Change{Status: ptr(Done)})
	next := f.get(id + 1)
	if next.Date != "2027-01-11" || next.Time != "09:00" || next.Priority != High || next.Repeat != "every 2 weeks" {
		t.Fatalf("next = %+v", next)
	}

	// The rule none ends the series and keeps the tasks.
	if got, err = f.Repeat(next.ID, "none"); err != nil {
		t.Fatal(err)
	}
	if last = got.Events[len(got.Events)-1]; got.Repeat != "none" || got.SeriesID != nil || last.Text != "" || last.OldRepeat != "every 2 weeks" || last.NewRepeat != "none" || f.count(&Series{}) != 0 {
		t.Fatalf("without a rule = %+v", got)
	}
	if old := f.get(id); old.Repeat != "none" || old.SeriesID != nil || old.Status != Done {
		t.Fatalf("the finished task of the ended series = %+v", old)
	}
	f.change(next.ID, Change{Status: ptr(Done)})
	if count := f.count(&Task{}); count != 2 {
		t.Fatalf("tasks = %d after the end of the series, want 2", count)
	}

	// A task of an ended series starts a new one from its date.
	f.change(next.ID, Change{Status: ptr(Open), Date: ptr("2027-01-13")})
	if got, err = f.Repeat(next.ID, "day"); err != nil || got.Slot != "2027-01-13" || got.Repeat != "every day" {
		t.Fatalf("a new series = %+v, %v", got, err)
	}
	f.on("2027-01-13")
	f.change(next.ID, Change{Status: ptr(Done)})
	equal(t, "rows", f.rows(), []string{"2027-01-01/2026-12-28 done", "2027-01-13/2027-01-13 done", "2027-01-14/2027-01-14 open"})
}

func TestSetRepeatRollsBack(t *testing.T) {
	f := setup(t)
	plain := f.add(Task{Title: "Plain", Date: today}).ID
	weekly := f.add(Task{Title: "Weekly", Date: today, Repeat: "week"}).ID
	for _, test := range []struct {
		operation, table string
		id               uint
		rule             string
	}{
		{"INSERT", "series", plain, "day"},
		{"INSERT", "events", plain, "day"},
		{"UPDATE", "tasks", plain, "day"},
		{"UPDATE", "series", weekly, "day"},
		{"INSERT", "events", weekly, "day"},
		{"DELETE", "series", weekly, "none"},
		{"INSERT", "events", weekly, "none"},
	} {
		repair := f.breakWrites(test.operation, test.table)
		if _, err := f.Repeat(test.id, test.rule); err == nil {
			t.Errorf("Repeat(%d, %s) gave no error when %s on %s is broken", test.id, test.rule, test.operation, test.table)
		}
		repair()
		if a, b := f.get(plain), f.get(weekly); a.Repeat != "none" || len(a.Events) != 1 || b.Repeat != "every week" || len(b.Events) != 1 || f.count(&Series{}) != 1 {
			t.Fatalf("%s on %s broken: tasks = %+v and %+v, want no change", test.operation, test.table, a, b)
		}
	}
}

func TestEdit(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Old", Description: "old text", Date: today, Tags: []string{"a", "b"}}).ID
	got, err := f.Edit(id, " New ", "", []string{"#B", "c"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "New" || got.Description != "" || got.Date != today || len(got.Events) != 1 {
		t.Fatalf("edited = %+v, want the new texts and no new event", got)
	}
	equal(t, "tags", got.Tags, []string{"b", "c"})
	if got, err = f.Edit(id, "New", "text", nil); err != nil || len(got.Tags) != 0 || got.Description != "text" || f.count(&Tag{}) != 0 {
		t.Fatalf("without tags = %+v, %v", got, err)
	}
	for name, test := range map[string]struct{ title, description string }{
		"no title":         {"  ", ""},
		"long title":       {strings.Repeat("a", MaxTitle+1), ""},
		"long description": {"a", strings.Repeat("a", MaxDescription+1)},
	} {
		if _, err := f.Edit(id, test.title, test.description, nil); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := f.Edit(id+99, "a", "", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing task: error = %v, want ErrNotFound", err)
	}

	if _, err := f.Edit(id, "New", "text", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ operation, table string }{{"DELETE", "tags"}, {"INSERT", "tags"}, {"UPDATE", "tasks"}} {
		repair := f.breakWrites(test.operation, test.table)
		if _, err := f.Edit(id, "Newer", "other", []string{"z"}); err == nil {
			t.Errorf("Edit gave no error when %s on %s is broken", test.operation, test.table)
		}
		repair()
		if got := f.get(id); got.Title != "New" || got.Description != "text" || !slices.Equal(got.Tags, []string{"a"}) {
			t.Fatalf("%s on %s broken: task = %+v, want no change", test.operation, test.table, got)
		}
	}
}

func TestAtomic(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Call", Date: today}).ID
	// All the steps or none: a late step that fails undoes the earlier ones.
	late := func(fail func(*Store) error) error {
		return f.Atomic(func(s *Store) error {
			if _, err := s.Edit(id, "Call the bank", "", []string{"money"}); err != nil {
				return err
			}
			if _, err := s.Change(id, Change{Text: "Moved", Date: ptr("2027-01-01")}); err != nil {
				return err
			}
			return fail(s)
		})
	}
	if err := late(func(s *Store) error { _, err := s.Repeat(id, "sometimes"); return err }); err == nil || !strings.Contains(err.Error(), "sometimes") {
		t.Fatalf("a bad rule gave %v", err)
	}
	repair := f.breakWrites("INSERT", "series")
	if err := late(func(s *Store) error { _, err := s.Repeat(id, "week"); return err }); err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("a broken write gave %v", err)
	}
	repair()
	if got := f.get(id); got.Title != "Call" || got.Tags != nil || got.Date != today || len(got.Events) != 1 || f.count(&Series{}) != 0 {
		t.Fatalf("after the failures the task is %+v, want no change", got)
	}
	if err := late(func(s *Store) error { _, err := s.Repeat(id, "week"); return err }); err != nil {
		t.Fatal(err)
	}
	if got := f.get(id); got.Title != "Call the bank" || got.Date != "2027-01-01" || got.Repeat != "every week" || len(got.Events) != 3 {
		t.Fatalf("after the update the task is %+v", got)
	}
}

func TestDelete(t *testing.T) {
	f := setup(t)
	keep := f.add(Task{Title: "Keep", Date: today, Tags: []string{"a"}}).ID
	id := f.add(Task{Title: "Drop", Date: today, Tags: []string{"a", "b"}}).ID
	f.change(id, Change{Text: "a comment"})

	repair := f.breakWrites("DELETE", "tasks")
	if err := f.Delete(id); err == nil {
		t.Fatal("Delete gave no error when the delete is broken")
	}
	repair()
	if err := f.Delete(id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Get(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get of the deleted task: error = %v, want ErrNotFound", err)
	}
	if err := f.Delete(id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second Delete: error = %v, want ErrNotFound", err)
	}
	if tasks, tags, events := f.count(&Task{}), f.count(&Tag{}), f.count(&Event{}); tasks != 1 || tags != 1 || events != 1 {
		t.Fatalf("rows = %d tasks, %d tags, %d events; want only those of the other task", tasks, tags, events)
	}
	if got := f.get(keep); got.Title != "Keep" || len(got.Events) != 1 || len(got.Tags) != 1 {
		t.Fatalf("the other task = %+v", got)
	}

	// A finished task of a series goes alone. The current one takes the
	// series with it, and the finished ones stay.
	first := f.add(Task{Title: "Daily", Date: today, Repeat: "day"}).ID
	f.change(first, Change{Status: ptr(Done)})
	f.change(first+1, Change{Status: ptr(Done)})
	second, current := first+1, first+2
	if err := f.Delete(first); err != nil {
		t.Fatal(err)
	}
	if got := f.get(current); got.Repeat != "every day" || f.count(&Series{}) != 1 {
		t.Fatalf("current after the delete of a finished task = %+v", got)
	}
	repair = f.breakWrites("DELETE", "series")
	if err := f.Delete(current); err == nil {
		t.Fatal("Delete gave no error when the delete of the series is broken")
	}
	repair()
	if got := f.get(current); got.Repeat != "every day" {
		t.Fatalf("current after the failed delete = %+v", got)
	}
	if err := f.Delete(current); err != nil {
		t.Fatal(err)
	}
	if got := f.get(second); got.Repeat != "none" || got.SeriesID != nil || got.Status != Done || f.count(&Series{}) != 0 {
		t.Fatalf("finished task after the end of the series = %+v", got)
	}
}

// names returns the titles of tasks with their marks: "!" for overdue
// and "*" for projected.
func names(tasks []Task) string {
	var names []string
	for _, task := range tasks {
		name := task.Title
		if task.Overdue {
			name += "!"
		}
		if task.Projected {
			name += "*"
		}
		names = append(names, name)
	}
	return strings.Join(names, " ")
}

// days returns the days of a view that have tasks, as "MM-DD: names".
func days(view View) []string {
	var days []string
	for _, day := range view.Days {
		if len(day.Tasks) > 0 {
			days = append(days, day.Date[5:]+": "+names(day.Tasks))
		}
	}
	return days
}

func (f *fixture) view(from, to string) View {
	f.t.Helper()
	view, err := f.View(from, to)
	if err != nil {
		f.t.Fatalf("View(%s, %s): %v", from, to, err)
	}
	return view
}

func TestViewOrderAndOverdue(t *testing.T) {
	f := setup(t)
	f.add(Task{Title: "low", Date: today, Priority: Low})
	f.add(Task{Title: "medium", Date: today})
	f.add(Task{Title: "late", Date: today, Time: "18:00", Priority: Low})
	f.add(Task{Title: "high", Date: today, Priority: High})
	f.add(Task{Title: "early", Date: today, Time: "8:00", Priority: Low})
	f.add(Task{Title: "high2", Date: today, Priority: High})
	f.add(Task{Title: "early-high", Date: today, Time: "8:00", Priority: High})
	f.add(Task{Title: "monday", Date: "2026-12-28"})
	f.add(Task{Title: "monday-done", Date: "2026-12-28"})
	f.change(9, Change{Status: ptr(Done)})
	f.add(Task{Title: "old", Date: "2026-12-01"})
	f.add(Task{Title: "older", Date: "2026-11-15", Time: "9:00"})
	f.add(Task{Title: "old-high", Date: "2026-12-01", Priority: High})
	f.add(Task{Title: "old-cancelled", Date: "2026-12-02"})
	f.change(13, Change{Status: ptr(Cancelled)})
	f.add(Task{Title: "january", Date: "2027-01-02"})

	// The week has today: the day of each task, and the open tasks of
	// the days before the week in their own list.
	from, to := Range(Week, today)
	view := f.view(from, to)
	if view.From != "2026-12-28" || view.To != "2027-01-03" || view.Today != today || len(view.Days) != 7 {
		t.Fatalf("view = %+v", view)
	}
	for i, want := range []string{"2026-12-28", "2026-12-29", "2026-12-30", "2026-12-31", "2027-01-01", "2027-01-02", "2027-01-03"} {
		if view.Days[i].Date != want {
			t.Fatalf("day %d = %s, want %s", i, view.Days[i].Date, want)
		}
	}
	equal(t, "week", days(view), []string{
		"12-28: monday! monday-done",
		"12-29: early-high early late high high2 medium low",
		"01-02: january",
	})
	if got := names(view.Overdue); got != "older! old-high! old!" {
		t.Fatalf("overdue = %s", got)
	}

	// The day view of today: the overdue task of Monday is in the list.
	view = f.view(today, today)
	equal(t, "today", days(view), []string{"12-29: early-high early late high high2 medium low"})
	if got := names(view.Overdue); got != "older! old-high! old! monday!" {
		t.Fatalf("overdue of today = %s", got)
	}

	// The month has today and all the overdue tasks: the list is empty.
	view = f.view(Range(Month, "2026-11-10"))
	if len(view.Overdue) != 0 {
		t.Fatalf("overdue of a range without today = %s", names(view.Overdue))
	}
	equal(t, "november", days(view), []string{"11-15: older!"})
	view = f.view("2026-11-01", "2026-12-31")
	if len(view.Overdue) != 0 {
		t.Fatalf("overdue when all are in the range = %s", names(view.Overdue))
	}
	equal(t, "two months", days(view), []string{
		"11-15: older!",
		"12-01: old-high! old!",
		"12-02: old-cancelled",
		"12-28: monday! monday-done",
		"12-29: early-high early late high high2 medium low",
	})

	// A range without today has no list, before or after today.
	if view = f.view("2026-12-28", "2026-12-28"); len(view.Overdue) != 0 || names(view.Days[0].Tasks) != "monday! monday-done" {
		t.Fatalf("yesterday = %+v", view)
	}
	if view = f.view("2027-01-01", "2027-01-31"); len(view.Overdue) != 0 || len(view.Days) != 31 {
		t.Fatalf("january = %+v", view)
	}

	for name, test := range map[string]struct{ from, to string }{
		"the end before the start": {"2026-12-30", "2026-12-29"},
		"no start":                 {"", today},
		"no end":                   {today, ""},
		"bad start":                {"31/02/2027", "2027-03-01"},
		"bad end":                  {today, "soon"},
	} {
		if _, err := f.View(test.from, test.to); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// The store reads the dates as the user writes them.
	if view = f.view("yesterday", "tomorrow"); view.From != "2026-12-28" || view.To != "2026-12-30" {
		t.Fatalf("view = %s to %s", view.From, view.To)
	}
}

func TestViewProjections(t *testing.T) {
	f := setup(t)
	f.on("2026-12-28")
	weekly := f.add(Task{Title: "weekly", Date: "2026-12-28", Time: "8:00", Priority: High, Repeat: "week", Tags: []string{"w"}})
	f.on("2026-12-20")
	f.add(Task{Title: "daily", Date: "2026-12-20", Repeat: "day"})
	f.on(today)
	f.add(Task{Title: "plain", Date: "2027-01-04"})

	// The open tasks of the series are late. The later occurrences are
	// calculated, never before today and never overdue.
	view := f.view("2026-12-20", "2027-01-05")
	equal(t, "projections", days(view), []string{
		"12-20: daily!",
		"12-28: weekly!",
		"12-29: daily*",
		"12-30: daily*",
		"12-31: daily*",
		"01-01: daily*",
		"01-02: daily*",
		"01-03: daily*",
		"01-04: weekly* daily* plain",
		"01-05: daily*",
	})
	if count := f.count(&Task{}); count != 3 {
		t.Fatalf("tasks = %d after a view, want 3: a view writes nothing", count)
	}

	// A calculated occurrence has the id and the texts of the current
	// task, and the time and priority of the series.
	f.change(weekly.ID, Change{Time: ptr("20:00"), Priority: ptr(Low)})
	projected := f.view("2027-01-04", "2027-01-04").Days[0].Tasks[0]
	if !projected.Projected || projected.Overdue || projected.ID != weekly.ID || projected.Title != "weekly" || projected.Date != "2027-01-04" || projected.Slot != "2027-01-04" ||
		projected.Time != "08:00" || projected.Priority != High || projected.Status != Open || projected.Repeat != "every week" || len(projected.Events) != 0 || !slices.Equal(projected.Tags, []string{"w"}) {
		t.Fatalf("projected = %+v", projected)
	}

	// The week of today has the overdue tasks of the series in the list.
	view = f.view(today, "2026-12-30")
	equal(t, "two days", days(view), []string{"12-29: daily*", "12-30: daily*"})
	if got := names(view.Overdue); got != "daily! weekly!" {
		t.Fatalf("overdue = %s", got)
	}

	// A range that starts after the next slots shows only its own.
	equal(t, "february", days(f.view("2027-02-01", "2027-02-02")), []string{"02-01: weekly* daily*", "02-02: daily*"})

	// A task moved onto the next slot absorbs it, and one moved after it
	// hides the slots before its date.
	f.change(weekly.ID, Change{Date: ptr("2027-01-04")})
	f.change(2, Change{Date: ptr("2027-01-02")})
	equal(t, "moved", days(f.view("2026-12-28", "2027-01-11")), []string{
		"01-02: daily",
		"01-03: daily*",
		"01-04: weekly daily* plain",
		"01-05: daily*", "01-06: daily*", "01-07: daily*", "01-08: daily*", "01-09: daily*", "01-10: daily*",
		"01-11: weekly* daily*",
	})

	// A closed task gives the next real one, and the projections go on
	// after it. A reopened old task projects nothing.
	f.on("2027-01-04")
	f.change(weekly.ID, Change{Status: ptr(Done)})
	f.change(2, Change{Status: ptr(Done)})
	f.change(2, Change{Status: ptr(Open)})
	equal(t, "closed", days(f.view("2027-01-02", "2027-01-18")), []string{
		"01-02: daily!",
		"01-04: weekly plain daily",
		"01-05: daily*", "01-06: daily*", "01-07: daily*", "01-08: daily*", "01-09: daily*", "01-10: daily*",
		"01-11: weekly daily*",
		"01-12: daily*", "01-13: daily*", "01-14: daily*", "01-15: daily*", "01-16: daily*", "01-17: daily*",
		"01-18: weekly* daily*",
	})

	// A series whose last task is closed projects nothing: an older
	// version gave a rule to a finished task.
	if _, err := f.Repeat(3, "day"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&Task{}).Where("id = 3").Update("status", Done).Error; err != nil {
		t.Fatal(err)
	}
	equal(t, "closed series", days(f.view("2027-01-04", "2027-01-06")), []string{"01-04: weekly plain daily", "01-05: daily*", "01-06: daily*"})
}

func TestSearch(t *testing.T) {
	f := setup(t)
	water := f.add(Task{Title: "Beber água", Description: "Dois litros por dia", Date: today, Tags: []string{"saúde"}})
	f.add(Task{Title: "Pay the water bill", Date: "2026-12-30", Tags: []string{"home"}})
	call := f.add(Task{Title: "Call João", Date: "2026-12-28", Tags: []string{"home", "family"}})
	f.change(call.ID, Change{Text: "He asked about the Água invoice", Status: ptr(Done)})
	f.add(Task{Title: "Cancelled thing", Date: "2026-12-27"})
	f.change(4, Change{Status: ptr(Cancelled)})

	for name, test := range map[string]struct{ text, tag, want string }{
		"accents and case":             {"AGUA", "", "Call João Beber água"},
		"accent in the query":          {"joão", "", "Call João"},
		"no accent in the query":       {"joao", "", "Call João"},
		"words in different fields":    {"beber litros saude", "", "Beber água"},
		"every word must match":        {"beber bill", "", ""},
		"a comment only":               {"invoice", "", "Call João"},
		"title and comment":            {"call invoice", "", "Call João"},
		"a tag":                        {"family", "", "Call João"},
		"part of a word":               {"wat", "", "Pay the water bill"},
		"all statuses":                 {"cancelled", "", "Cancelled thing"},
		"a tag filter":                 {"", "#Home", "Call João Pay the water bill"},
		"a tag filter and a text":      {"water", "home", "Pay the water bill"},
		"a tag filter is a whole tag":  {"", "hom", ""},
		"a tag filter with an accent":  {"", "saúde", "Beber água"},
		"a tag filter without accent":  {"", "Saude", "Beber água"},
		"nothing matches":              {"zebra", "", ""},
		"no text and no tag gives all": {"  ", "", "Cancelled thing Call João Beber água Pay the water bill"},
	} {
		tasks, err := f.Search(test.text, test.tag)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.ReplaceAll(names(tasks), "!", ""); got != test.want {
			t.Errorf("%s: Search(%q, %q) = %q, want %q", name, test.text, test.tag, got, test.want)
		}
	}
	tasks, err := f.Search("beber", "")
	if err != nil || len(tasks) != 1 || tasks[0].ID != water.ID || !slices.Equal(tasks[0].Tags, []string{"saúde"}) || len(tasks[0].Events) != 1 {
		t.Fatalf("Search(beber) = %+v, %v", tasks, err)
	}
}

func TestHistory(t *testing.T) {
	f := setup(t)
	f.on("2026-12-10")
	report := f.add(Task{Title: "Report", Date: "2026-12-15"}).ID
	f.on("2026-12-12")
	dentist := f.add(Task{Title: "Dentist", Date: "2026-12-20"}).ID
	f.on("2026-12-14")
	f.change(report, Change{Date: ptr("2026-12-22"), Text: "Waiting for the números"})
	f.on("2026-12-16")
	f.change(dentist, Change{Text: "Call to confirm"})
	f.on("2026-12-22")
	f.change(report, Change{Date: ptr("2027-01-08"), Priority: ptr(High)})
	f.on("2026-12-23")
	f.change(dentist, Change{Status: ptr(Done), Text: "report from the doctor"})

	describe := func(events []Event) []string {
		var lines []string
		for _, event := range events {
			if event.TaskID == 0 || event.ID == 0 {
				t.Fatalf("event without ids: %+v", event)
			}
			lines = append(lines, strings.TrimSpace(fmt.Sprintf("%s %s>%s %s", event.Title, event.OldDate, event.NewDate, event.Text)))
		}
		return lines
	}
	all := []string{
		"Report >2026-12-15",
		"Dentist >2026-12-20",
		"Report 2026-12-15>2026-12-22 Waiting for the números",
		"Dentist 2026-12-20>2026-12-20 Call to confirm",
		"Report 2026-12-22>2027-01-08",
		"Dentist 2026-12-20>2026-12-20 report from the doctor",
	}
	for name, test := range map[string]struct {
		from, to, text string
		moved          bool
		want           []string
	}{
		"all, the oldest first":           {want: all},
		"moved only":                      {moved: true, want: []string{all[2], all[4]}},
		"recorded in the range":           {from: "2026-12-12", to: "2026-12-14", want: []string{all[1], all[2]}},
		"recorded or old date in range":   {from: "2026-12-15", to: "2026-12-16", want: []string{all[2], all[3]}},
		"old date in range, recorded out": {from: "2026-12-20", to: "2026-12-21", want: []string{all[3], all[5]}},
		"only a start":                    {from: "2026-12-22", want: []string{all[4], all[5]}},
		"only an end":                     {to: "2026-12-11", want: []string{all[0]}},
		"dates as the user writes them":   {from: "10/12/2026", to: "11/12/2026", want: []string{all[0]}},
		"text in the event":               {text: "NUMEROS", want: []string{all[2]}},
		"text in the title or the event":  {text: "report", want: []string{all[0], all[2], all[4], all[5]}},
		"every word":                      {text: "dentist confirm", want: []string{all[3]}},
		"moved, in a range, with a text":  {from: "2026-12-01", to: "2026-12-15", text: "waiting", moved: true, want: []string{all[2]}},
		"nothing":                         {text: "zebra"},
	} {
		events, err := f.History(test.from, test.to, test.text, test.moved)
		if err != nil {
			t.Fatal(err)
		}
		if got := describe(events); !slices.Equal(got, test.want) {
			t.Errorf("%s:\n got %q\nwant %q", name, got, test.want)
		}
	}
	for name, test := range map[string]struct{ from, to string }{"bad start": {"soon", ""}, "bad end": {"", "31/02/2027"}} {
		if _, err := f.History(test.from, test.to, "", false); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// An event is recorded in UTC, and its day is the local one: 23:30 in a
// zone three hours behind UTC is the next day in UTC.
func TestLocalDays(t *testing.T) {
	f := setup(t)
	f.now = time.Date(2026, 12, 29, 23, 30, 0, 0, time.FixedZone("behind", -3*60*60))
	added := f.add(Task{Title: "Late", Date: "today"})
	if added.Date != today || f.Today() != today || !f.Now().Equal(f.now) || f.Now().Location() != f.now.Location() {
		t.Fatalf("date = %s, today = %s, now = %s; want %s", added.Date, f.Today(), f.Now(), today)
	}
	if got := added.Events[0].At.Format(time.RFC3339); got != "2026-12-30T02:30:00Z" {
		t.Fatalf("event at %s, want 2026-12-30T02:30:00Z", got)
	}
	if events, err := f.History(today, today, "", false); err != nil || len(events) != 1 {
		t.Fatalf("History of the local day = %+v, %v; want the event", events, err)
	}
	if events, err := f.History("2026-12-30", "2026-12-30", "", false); err != nil || len(events) != 0 {
		t.Fatalf("History of the next day = %+v, %v; want none", events, err)
	}
}

func TestGet(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Report", Date: "yesterday", Tags: []string{"b", "a"}, Repeat: "2 weeks"}).ID
	f.change(id, Change{Date: ptr("today")})
	f.change(id, Change{Text: "a comment"})
	f.change(id, Change{Date: ptr("tomorrow"), Text: "again"})
	got := f.get(id)
	if got.Repeat != "every 2 weeks" || got.Moves != 2 || got.Overdue || len(got.Events) != 4 {
		t.Fatalf("got = %+v", got)
	}
	equal(t, "tags", got.Tags, []string{"a", "b"})
	for i := 1; i < len(got.Events); i++ {
		if got.Events[i-1].ID >= got.Events[i].ID {
			t.Fatalf("events are not in order: %+v", got.Events)
		}
	}
	f.on("2026-12-31")
	if got = f.get(id); !got.Overdue {
		t.Fatalf("a day later = %+v, want overdue", got)
	}
	f.change(id, Change{Status: ptr(Done)})
	if got = f.get(id); got.Overdue {
		t.Fatalf("done = %+v, want not overdue", got)
	}
	if _, err := f.Get(id + 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing task: error = %v, want ErrNotFound", err)
	}
}

func TestClosedDatabase(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Report", Date: today}).ID
	connection, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := connection.Close(); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"Add":      func() error { _, err := f.Add(Task{Title: "a", Date: today}, ""); return err },
		"Get":      func() error { _, err := f.Get(id); return err },
		"Change":   func() error { _, err := f.Change(id, Change{Text: "a"}); return err },
		"Edit":     func() error { _, err := f.Edit(id, "a", "", nil); return err },
		"Repeat":   func() error { _, err := f.Repeat(id, "day"); return err },
		"Reason":   func() error { _, err := f.Reason(id, "a"); return err },
		"Subtasks": func() error { _, err := f.Subtasks(id, Checklist{Add: []string{"a"}}); return err },
		"Update":   func() error { _, err := f.Update(id, Update{Change: Change{Text: "a"}}); return err },
		"Delete":   func() error { return f.Delete(id) },
		"View":     func() error { _, err := f.View(today, today); return err },
		"Search":   func() error { _, err := f.Search("a", ""); return err },
		"History":  func() error { _, err := f.History("", "", "", false); return err },
	} {
		if err := call(); err == nil || errors.Is(err, ErrNotFound) {
			t.Errorf("%s on a closed database: error = %v, want a database error", name, err)
		}
	}
}

// The models migrate more than one time, and then nothing is pending.
func TestModels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "planus.db")
	for range 2 {
		if _, err := storage.Init(path, Models()...); err != nil {
			t.Fatal(err)
		}
	}
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if pending, err := storage.Pending(db, Models()...); err != nil || len(pending) != 0 {
		t.Fatalf("Pending = %v, %v; want none", pending, err)
	}
}

// A weekday rule pins its weekday: the task keeps its date, and its slot
// is that weekday on or before the date.
func TestWeekdayRule(t *testing.T) {
	f := setup(t)
	gym := f.add(Task{Title: "Gym", Date: "wednesday", Repeat: "friday"})
	if gym.Date != "2026-12-30" || gym.Slot != "2026-12-25" || gym.Repeat != "every week" {
		t.Fatalf("gym = %+v, want Wednesday with the slot of the Friday before", gym)
	}
	equal(t, "projections", days(f.view("2026-12-30", "2027-01-08")), []string{
		"12-30: Gym", "01-01: Gym*", "01-08: Gym*"})
	if done := f.change(gym.ID, Change{Status: ptr(Done)}); done.Next == nil || done.Next.Date != "2027-01-01" {
		t.Fatalf("next of the gym = %+v, want Friday 2027-01-01", done.Next)
	}

	// Without a date, the first such weekday from today, today included.
	for rule, want := range map[string]string{"tuesday": today, "Fri": "2027-01-01", "every monday": "2027-01-04"} {
		if got := f.add(Task{Title: rule, Repeat: rule}); got.Date != want || got.Slot != want {
			t.Errorf("%s without a date = %s/%s, want %s", rule, got.Date, got.Slot, want)
		}
	}

	// Another weekday on a weekly task is a real change; the same is not.
	id := f.add(Task{Title: "Weekly", Date: "2026-12-30", Repeat: "week"}).ID
	for _, rule := range []string{"wednesday", "week"} {
		if _, err := f.Repeat(id, rule); !errors.Is(err, ErrNoChange) {
			t.Errorf("%s: error = %v, want ErrNoChange", rule, err)
		}
	}
	got, err := f.Repeat(id, "monday")
	if err != nil {
		t.Fatal(err)
	}
	if last := got.Events[len(got.Events)-1]; got.Date != "2026-12-30" || got.Slot != "2026-12-30" || got.Series.Start != "2026-12-28" ||
		last.OldRepeat != "every week" || last.NewRepeat != "every monday" || last.Text != "" || f.count(&Series{}) != 5 {
		t.Fatalf("pinned to Monday = %+v", got)
	}
	if done := f.change(id, Change{Status: ptr(Done)}); done.Next == nil || done.Next.Date != "2027-01-04" {
		t.Fatalf("next = %+v, want Monday 2027-01-04", done.Next)
	}
	// A task without a series, and a rule of another unit.
	plain := f.add(Task{Title: "Plain", Date: "2026-12-31"}).ID
	if got, err = f.Repeat(plain, "sat"); err != nil || got.Slot != "2026-12-26" || got.Date != "2026-12-31" || got.Events[1].NewRepeat != "every saturday" {
		t.Fatalf("a new pinned series = %+v, %v", got, err)
	}
}

// The repeat changes only on the current occurrence, and on an open task.
func TestRepeatOnlyOnTheCurrentOpenTask(t *testing.T) {
	f := setup(t)
	first := f.add(Task{Title: "Daily", Date: today, Repeat: "day"})
	if !first.Current() {
		t.Fatal("the first task is not the current one")
	}
	done := f.change(first.ID, Change{Status: ptr(Done)})
	if done.Current() || done.Next == nil || !f.get(done.Next.ID).Current() {
		t.Fatalf("done = %+v, want the next one as the current", done)
	}
	for _, rule := range []string{"none", "week"} {
		if _, err := f.Repeat(first.ID, rule); err == nil || !strings.Contains(err.Error(), "task 1 is a past occurrence: change the repeat on task 2") {
			t.Errorf("%s on a past occurrence: error = %v", rule, err)
		}
	}
	plain := f.add(Task{Title: "Plain", Date: today})
	if plain.Current() {
		t.Fatal("a task without a series is current")
	}
	f.change(plain.ID, Change{Status: ptr(Cancelled)})
	if _, err := f.Repeat(plain.ID, "day"); err == nil || !strings.Contains(err.Error(), "the task is cancelled: reopen it to change its repeat") {
		t.Errorf("a rule on a closed task: error = %v", err)
	}
	if got := f.get(2); got.Repeat != "every day" || len(got.Events) != 1 || f.count(&Series{}) != 1 {
		t.Fatalf("the current task after the refused changes = %+v", got)
	}
}

// Change tells the next occurrence only when it created it.
func TestNext(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Daily", Date: today, Repeat: "day", Tags: []string{"a"}}).ID
	if got := f.change(id, Change{Text: "a comment"}); got.Next != nil {
		t.Fatalf("next after a comment = %+v", got.Next)
	}
	got := f.change(id, Change{Status: ptr(Done)})
	if got.Next == nil || got.Next.ID != id+1 || got.Next.Date != "2026-12-30" || got.Next.Repeat != "every day" || !slices.Equal(got.Next.Tags, []string{"a"}) {
		t.Fatalf("next = %+v", got.Next)
	}
	if got = f.change(id, Change{Status: ptr(Open)}); got.Next != nil {
		t.Fatalf("next after the reopen = %+v", got.Next)
	}
	if got = f.change(id, Change{Status: ptr(Done)}); got.Next != nil {
		t.Fatalf("next after the second close = %+v", got.Next)
	}
}

// No date is after 2200, so no count of slots runs without end.
func TestDateRange(t *testing.T) {
	f := setup(t)
	if _, err := f.Add(Task{Title: "far", Date: "9999-12-31", Repeat: "day"}, ""); err == nil || !strings.Contains(err.Error(), "from 1970 to 2200") {
		t.Fatalf("a far date: error = %v", err)
	}
	id := f.add(Task{Title: "Last", Date: today}).ID
	if _, err := f.Change(id, Change{Date: ptr("2201-01-01")}); err == nil {
		t.Fatal("a move to a far date gave no error")
	}
	for _, test := range [][2]string{{"1969-12-29", "1970-01-04"}, {"2200-12-29", "2201-01-04"}} {
		if _, err := f.View(test[0], test[1]); err == nil {
			t.Errorf("View(%s, %s) gave no error", test[0], test[1])
		}
	}
	if _, err := f.History("", "2201-01-01", "", false); err == nil {
		t.Error("History to a far date gave no error")
	}
	// The series ends after the last date.
	last := f.add(Task{Title: "Last day", Date: "2200-12-31", Repeat: "day"})
	if view := f.view("2200-12-31", "2200-12-31"); names(view.Days[0].Tasks) != "Last day" {
		t.Fatalf("view of the last day = %+v", view)
	}
	if got := f.change(last.ID, Change{Status: ptr(Done)}); got.Next != nil || f.count(&Task{}) != 2 {
		t.Fatalf("after the last day: next = %+v, tasks = %d", got.Next, f.count(&Task{}))
	}
	// A far date of an old database ends too.
	series := Series{Start: "9999-12-31", Every: 1, Unit: Day}
	if err := f.db.Create(&series).Error; err != nil {
		t.Fatal(err)
	}
	old := Task{Title: "Old", Date: "9999-12-31", Slot: "9999-12-31", Status: Open, Priority: Medium, SeriesID: &series.ID}
	if err := f.db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	f.view(today, "2027-01-31")
	if got := f.change(old.ID, Change{Status: ptr(Done), Date: ptr(today)}); got.Next != nil {
		t.Fatalf("next of a far task = %+v", got.Next)
	}
}

func TestReason(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Report", Date: today}).ID
	if _, err := f.Reason(id, "why"); err == nil || !strings.Contains(err.Error(), "task 1 has no move") {
		t.Fatalf("without a move: error = %v", err)
	}
	f.change(id, Change{Date: ptr("tomorrow"), Text: "first"})
	f.change(id, Change{Date: ptr("friday")})
	f.change(id, Change{Text: "a comment"})
	for name, text := range map[string]string{"empty": "  ", "long": strings.Repeat("a", MaxText+1)} {
		if _, err := f.Reason(id, text); err == nil {
			t.Errorf("%s reason: no error", name)
		}
	}
	repair := f.breakWrites("UPDATE", "events")
	if _, err := f.Reason(id, "why"); err == nil {
		t.Fatal("Reason gave no error when the write is broken")
	}
	repair()
	got, err := f.Reason(id, " the client was away ")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != 4 || got.Events[1].Text != "first" || got.Events[2].Text != "the client was away" || got.Events[3].Text != "a comment" {
		t.Fatalf("events = %+v", got.Events)
	}
	if events, err := f.History("", "", "", true); err != nil || len(events) != 2 || events[1].Text != "the client was away" {
		t.Fatalf("moves = %+v, %v", events, err)
	}
	if _, err := f.Reason(id, "again"); err == nil || !strings.Contains(err.Error(), "already has a reason") {
		t.Fatalf("a second reason: error = %v", err)
	}
	if _, err := f.Reason(id+99, "why"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing task: error = %v, want ErrNotFound", err)
	}
}

func TestUpdate(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Gym", Date: today, Repeat: "week", Tags: []string{"a"}}).ID

	// The same rule again is not an error: the rest is saved.
	got, err := f.Update(id, Update{Change: Change{Priority: ptr(High)}, Repeat: ptr("week")})
	if err != nil || got.Priority != High || len(got.Events) != 2 {
		t.Fatalf("same rule and a priority = %+v, %v", got, err)
	}
	if got, err = f.Update(id, Update{Repeat: ptr("every week")}); err != nil || len(got.Events) != 2 {
		t.Fatalf("only the same rule = %+v, %v", got, err)
	}
	// All in one call. A new rule counts from the new date.
	got, err = f.Update(id, Update{
		Change: Change{Text: "busy", Date: ptr("2026-12-31")}, Title: ptr("Gym at home"), Description: ptr("legs"),
		Tags: []string{"b,c"}, Repeat: ptr("2 weeks"),
	})
	if err != nil || got.Title != "Gym at home" || got.Description != "legs" || !slices.Equal(got.Tags, []string{"b", "c"}) ||
		got.Date != "2026-12-31" || got.Repeat != "every 2 weeks" || len(got.Events) != 4 || got.Next != nil {
		t.Fatalf("all in one = %+v, %v", got, err)
	}
	// Values left out stay; empty tags remove them.
	if got, err = f.Update(id, Update{Description: ptr("")}); err != nil || got.Title != "Gym at home" || got.Description != "" || len(got.Tags) != 2 {
		t.Fatalf("only the description = %+v, %v", got, err)
	}
	if got, err = f.Update(id, Update{Tags: []string{}}); err != nil || len(got.Tags) != 0 || got.Title != "Gym at home" {
		t.Fatalf("without tags = %+v, %v", got, err)
	}
	// The reason of the last move, afterwards.
	if _, err = f.Update(id, Update{MoveReason: "why"}); err == nil || !strings.Contains(err.Error(), "already has a reason") {
		t.Fatalf("a second reason: error = %v", err)
	}
	f.change(id, Change{Date: ptr("2027-01-02")})
	if got, err = f.Update(id, Update{MoveReason: "rain"}); err != nil || got.Events[len(got.Events)-1].Text != "rain" {
		t.Fatalf("with the reason = %+v, %v", got, err)
	}
	// A close tells the next occurrence.
	if got, err = f.Update(id, Update{Change: Change{Status: ptr(Done)}}); err != nil || got.Next == nil || got.Next.Date != "2027-01-12" {
		t.Fatalf("done = %+v, %v", got, err)
	}
	// The end of the series comes before the close: no next one.
	next := got.Next.ID
	if got, err = f.Update(next, Update{Change: Change{Status: ptr(Done)}, Repeat: ptr("none")}); err != nil || got.Next != nil || got.Repeat != "none" || f.count(&Task{}) != 2 {
		t.Fatalf("done and ended = %+v, %v", got, err)
	}

	// Nothing to change, a bad value, a missing task: an error and no change.
	events := len(f.get(id).Events)
	if _, err = f.Update(id, Update{}); !errors.Is(err, ErrNoChange) {
		t.Errorf("empty update: error = %v, want ErrNoChange", err)
	}
	for name, update := range map[string]Update{
		"bad rule":            {Change: Change{Text: "x"}, Repeat: ptr("sometimes")},
		"bad title":           {Change: Change{Text: "x"}, Title: ptr(" ")},
		"bad date":            {Title: ptr("Other"), Change: Change{Date: ptr("someday")}},
		"rule on a past task": {Title: ptr("Other"), Change: Change{Text: "x"}, Repeat: ptr("day")},
		"end on a past task":  {Title: ptr("Other"), Repeat: ptr("none")},
		"no move":             {Title: ptr("Other"), MoveReason: "x"},
	} {
		target := id
		if name == "no move" {
			target = next
		}
		if name == "end on a past task" {
			// The series is over: a task with a new one.
			target = f.add(Task{Title: "Daily", Date: today, Repeat: "day"}).ID
			f.change(target, Change{Status: ptr(Done)})
		}
		if _, err = f.Update(target, update); err == nil || errors.Is(err, ErrNoChange) {
			t.Errorf("%s: error = %v, want an error", name, err)
		}
		if got := f.get(target); got.Title == "Other" {
			t.Errorf("%s: the title changed", name)
		}
	}
	if got := f.get(id); len(got.Events) != events {
		t.Fatalf("events = %d after the refused updates, want %d", len(got.Events), events)
	}
	if _, err = f.Update(id+99, Update{Change: Change{Text: "x"}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing task: error = %v, want ErrNotFound", err)
	}
}

// The timeline is in the order of the ids also when SQLite gives rows
// without an order in another one.
func TestEventsOrder(t *testing.T) {
	f := setup(t)
	connection, err := f.db.DB()
	if err != nil {
		t.Fatal(err)
	}
	connection.SetMaxOpenConns(1)
	if err := f.db.Exec("PRAGMA reverse_unordered_selects = ON").Error; err != nil {
		t.Fatal(err)
	}
	id := f.add(Task{Title: "Report", Date: today}).ID
	f.change(id, Change{Text: "one"})
	f.change(id, Change{Text: "two"})
	var texts []string
	for _, event := range f.get(id).Events {
		texts = append(texts, event.Text)
	}
	equal(t, "timeline", texts, []string{"", "one", "two"})
	found, err := f.Search("report", "")
	if err != nil || len(found) != 1 || found[0].Events[2].Text != "two" {
		t.Fatalf("Search = %+v, %v", found, err)
	}
}

// list returns the subtasks of a task as "[x] title" texts.
func list(task Task) []string {
	var rows []string
	for _, sub := range task.Subtasks {
		mark := "[ ] "
		if sub.Done {
			mark = "[x] "
		}
		rows = append(rows, mark+sub.Title)
	}
	return rows
}

func TestSubtasks(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Paint the room", Date: today}).ID
	if done, total := f.get(id).Progress(); done != 0 || total != 0 {
		t.Fatalf("Progress without subtasks = %d/%d, want 0/0", done, total)
	}

	got, err := f.Subtasks(id, Checklist{Add: []string{" Buy paint ", "Paint the wall", "Clean"}})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "added", list(got), []string{"[ ] Buy paint", "[ ] Paint the wall", "[ ] Clean"})

	got, err = f.Subtasks(id, Checklist{Done: []int{1, 3}})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "done", list(got), []string{"[x] Buy paint", "[ ] Paint the wall", "[x] Clean"})
	if done, total := got.Progress(); done != 2 || total != 3 {
		t.Fatalf("Progress = %d/%d, want 2/3", done, total)
	}

	// The numbers are the ones of the list before the call.
	got, err = f.Subtasks(id, Checklist{Undone: []int{1}, Remove: []int{2}, Add: []string{"Open the window"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"[ ] Buy paint", "[x] Clean", "[ ] Open the window"}
	equal(t, "all at once", list(got), want)
	if events := len(got.Events); events != 1 {
		t.Fatalf("the timeline has %d events, want 1: subtasks are not in it", events)
	}

	for name, c := range map[string]Checklist{
		"nothing":        {},
		"number 0":       {Done: []int{0}},
		"number 4":       {Remove: []int{4}, Done: []int{1}},
		"empty title":    {Add: []string{"Good", "  "}, Done: []int{1}},
		"too long title": {Add: []string{strings.Repeat("a", MaxTitle+1)}},
	} {
		if _, err := f.Subtasks(id, c); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := f.Subtasks(id, Checklist{}); !errors.Is(err, ErrNoChange) {
		t.Fatalf("nothing: error = %v, want ErrNoChange", err)
	}
	if _, err := f.Subtasks(id+1, Checklist{Add: []string{"a"}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown task: error = %v, want ErrNotFound", err)
	}
	for _, operation := range []string{"INSERT", "DELETE"} {
		repair := f.breakWrites(operation, "subtasks")
		if _, err := f.Subtasks(id, Checklist{Done: []int{1}, Remove: []int{3}, Add: []string{"More"}}); err == nil {
			t.Fatalf("no error when %s is broken", operation)
		}
		repair()
	}
	equal(t, "after the errors", list(f.get(id)), want)

	// A search finds the title of a subtask.
	found, err := f.Search("WINDOW", "")
	if err != nil || names(found) != "Paint the room" {
		t.Fatalf("Search = %q, %v; want the task", names(found), err)
	}

	if err := f.Delete(id); err != nil {
		t.Fatal(err)
	}
	if count := f.count(&Subtask{}); count != 0 {
		t.Fatalf("%d subtasks stay after the delete of the task", count)
	}
}

func TestAddWithSubtasks(t *testing.T) {
	f := setup(t)
	got := f.add(Task{Title: "Trip", Date: today, Subtasks: []Subtask{{Title: " Passport ", Done: true}, {Title: "Tickets"}}})
	equal(t, "added", list(got), []string{"[ ] Passport", "[ ] Tickets"})
	if _, err := f.Add(Task{Title: "Trip", Date: today, Subtasks: []Subtask{{Title: ""}}}, ""); err == nil {
		t.Fatal("a subtask without a title gave no error")
	}
}

// The next occurrence and the later ones have the same subtasks, open.
func TestSubtasksRepeat(t *testing.T) {
	f := setup(t)
	id := f.add(Task{Title: "Clean", Date: today, Repeat: "day", Subtasks: []Subtask{{Title: "Kitchen"}, {Title: "Bath"}}}).ID
	if _, err := f.Subtasks(id, Checklist{Done: []int{1}}); err != nil {
		t.Fatal(err)
	}
	tomorrow := day(today).AddDate(0, 0, 1).Format(isoDate)
	projected := f.view(tomorrow, tomorrow).Days[0].Tasks[0]
	equal(t, "projected", list(projected), []string{"[ ] Kitchen", "[ ] Bath"})

	closed := f.change(id, Change{Status: ptr(Done)})
	equal(t, "closed", list(closed), []string{"[x] Kitchen", "[ ] Bath"})
	equal(t, "next", list(*closed.Next), []string{"[ ] Kitchen", "[ ] Bath"})
}
