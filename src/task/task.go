// Package task holds the to-do tasks of the user: each has a day, an
// optional time, a priority, tags and a timeline of what happened to it.
// A task can repeat: its series gives the day of each occurrence.
package task

import "time"

// The priorities of a task.
const (
	High   = "high"
	Medium = "medium"
	Low    = "low"
)

// The statuses of a task.
const (
	Open      = "open"
	Done      = "done"
	Cancelled = "cancelled"
)

// The units of a repeat rule, and of Range.
const (
	Day   = "day"
	Week  = "week"
	Month = "month"
	Year  = "year"
)

const (
	// MaxTitle, MaxDescription and MaxText are the limits of the texts, in
	// characters. MaxText is the limit of the text of an event.
	MaxTitle       = 100
	MaxDescription = 500
	MaxText        = 1000
	// MaxEvery is the largest number of units in a repeat rule.
	MaxEvery = 1000
)

// Priorities returns the priorities, the most important first.
func Priorities() []string { return []string{High, Medium, Low} }

// Statuses returns the statuses of a task.
func Statuses() []string { return []string{Open, Done, Cancelled} }

// Task is one thing to do on a day.
type Task struct {
	ID          uint   `gorm:"primaryKey"`
	Title       string `gorm:"size:100"`
	Description string `gorm:"size:500"`
	// Date is the local day of the task, as YYYY-MM-DD. Time is HH:MM, or
	// empty for no time.
	Date     string `gorm:"size:10"`
	Time     string `gorm:"size:5"`
	Priority string
	Status   string
	// SeriesID is the series of a task that repeats. Slot is the day the
	// series gave to the task: it stays when the task moves.
	SeriesID *uint  `gorm:"uniqueIndex:idx_tasks_series_slot"`
	Slot     string `gorm:"size:10;uniqueIndex:idx_tasks_series_slot"`

	Series  *Series `json:"-"`
	TagRows []Tag   `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	// Events is the timeline of the task, the oldest first.
	Events []Event `gorm:"constraint:OnDelete:CASCADE"`
	// Subtasks is the to-do list inside the task, in the order it was
	// written.
	Subtasks []Subtask `gorm:"constraint:OnDelete:CASCADE"`

	// The store fills the fields below. Repeat is the rule in words, as
	// Describe gives it. Moves counts the changes of the date. Overdue is
	// an open task of a day before today. Projected is an occurrence that
	// is not in the database yet: it has the ID of the current task of its
	// series.
	Tags      []string `gorm:"-"`
	Repeat    string   `gorm:"-"`
	Moves     int      `gorm:"-"`
	Overdue   bool     `gorm:"-"`
	Projected bool     `gorm:"-"`
	// Next is the next occurrence, when the change that returned the task
	// created it.
	Next *Task `gorm:"-" json:"-"`
}

// Current reports whether the task is the current occurrence of a
// series: closing it creates the next one, and deleting it ends the
// repeat. It needs a task from Get or from a change.
func (t Task) Current() bool { return t.Series != nil && t.Series.current().ID == t.ID }

// Progress returns how many subtasks are done, and how many the task
// has.
func (t Task) Progress() (done, total int) {
	for _, sub := range t.Subtasks {
		if sub.Done {
			done++
		}
	}
	return done, len(t.Subtasks)
}

// fresh returns the subtasks for another occurrence of the task: the
// same titles, not done.
func (t Task) fresh() []Subtask {
	var subs []Subtask
	for _, sub := range t.Subtasks {
		subs = append(subs, Subtask{Title: sub.Title})
	}
	return subs
}

// Subtask is one item of the to-do list inside a task: a title that is
// done or not.
type Subtask struct {
	ID     uint   `gorm:"primaryKey"`
	TaskID uint   `gorm:"index"`
	Title  string `gorm:"size:100"`
	Done   bool
}

// Tag is one tag of a task.
type Tag struct {
	TaskID uint   `gorm:"primaryKey"`
	Name   string `gorm:"primaryKey"`
}

// Series is the repeat rule of a task: occurrence k is on Start plus k
// times Every units. Only its last occurrence waits as a task; closing
// that task creates the next one.
type Series struct {
	ID    uint   `gorm:"primaryKey"`
	Start string `gorm:"size:10"`
	Every int
	Unit  string
	// Time and Priority are what a new occurrence gets.
	Time     string `gorm:"size:5"`
	Priority string

	Tasks []Task `gorm:"constraint:OnDelete:SET NULL" json:"-"`
}

// Event is one entry of the timeline of a task: its creation, a comment
// or a change. The old values of the creation are empty.
type Event struct {
	ID     uint `gorm:"primaryKey"`
	TaskID uint `gorm:"index"`
	// At is when the event was recorded, in UTC.
	At   time.Time
	Text string `gorm:"size:1000"`

	OldDate, NewDate         string
	OldTime, NewTime         string
	OldPriority, NewPriority string
	OldStatus, NewStatus     string
	// OldRepeat and NewRepeat are the repeat rule in words, as Describe
	// gives it, when the event changed it.
	OldRepeat, NewRepeat string

	// Title is the title of the task. History fills it.
	Title string `gorm:"-"`
}

// Moved reports whether the event changed the date of the task.
func (e Event) Moved() bool { return e.OldDate != "" && e.OldDate != e.NewDate }

// Models returns the models of the package, for the migration.
func Models() []any { return []any{&Series{}, &Task{}, &Tag{}, &Event{}, &Subtask{}} }
