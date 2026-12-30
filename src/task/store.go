package task

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"gorm.io/gorm"
)

var (
	// ErrNotFound means that no task has the id.
	ErrNotFound = errors.New("task not found")
	// ErrNoChange means that a change has no text and no new value.
	ErrNoChange = errors.New("nothing to change")
)

// Store reads and writes the tasks.
type Store struct {
	db  *gorm.DB
	now func() time.Time
}

// New returns a store on a database that has Models. now is the clock:
// its zone gives the local day.
func New(db *gorm.DB, now func() time.Time) *Store { return &Store{db: db, now: now} }

// Now returns the time of the clock of the store, in its zone.
func (s *Store) Now() time.Time { return s.now() }

// Today returns the local day, as YYYY-MM-DD.
func (s *Store) Today() string { return s.now().Format(isoDate) }

// Atomic runs steps on a store whose writes are one transaction: an
// error of steps undoes all of them.
func (s *Store) Atomic(steps func(*Store) error) error {
	return s.db.Transaction(func(tx *gorm.DB) error { return steps(&Store{db: tx, now: s.now}) })
}

// Change is what happens to a task: a comment, new values, or both. A
// nil value stays as it is.
type Change struct {
	// Text is the comment or the reason. It is optional.
	Text                         string
	Date, Time, Priority, Status *string
}

// DayTasks is one day of a view with its tasks, in the order to show.
type DayTasks struct {
	Date  string
	Tasks []Task
}

// View is the tasks of a range of days.
type View struct {
	From, To, Today string
	// Overdue is the open tasks of the days before From, the oldest
	// first. It is empty when the range does not have today.
	Overdue []Task
	// Days has every day of the range. Its tasks are the real ones and
	// the later occurrences of the series, which are Projected.
	Days []DayTasks
}

// with adds what fill needs to a query of tasks.
func with(db *gorm.DB) *gorm.DB {
	byID := func(db *gorm.DB) *gorm.DB { return db.Order("id") }
	return db.Preload("TagRows").Preload("Series").Preload("Events", byID).Preload("Subtasks", byID)
}

// fill sets the fields of a task that are not columns.
func (s *Store) fill(t *Task) {
	t.Tags = nil
	for _, row := range t.TagRows {
		t.Tags = append(t.Tags, row.Name)
	}
	slices.Sort(t.Tags)
	var series Series
	if t.Series != nil {
		series = *t.Series
	}
	t.Repeat = Describe(series.Every, series.Unit)
	t.Moves = 0
	for _, event := range t.Events {
		if event.Moved() {
			t.Moves++
		}
	}
	t.Overdue = t.Status == Open && t.Date < s.Today()
}

// one reads a task with the tasks of its series.
func (s *Store) one(db *gorm.DB, id uint) (Task, error) {
	var t Task
	err := with(db).Preload("Series.Tasks").First(&t, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return t, fmt.Errorf("%w: %d", ErrNotFound, id)
	}
	s.fill(&t)
	return t, err
}

// all reads every task, in the order to show.
// shortcut: views, searches and the history filter in Go, move the
// filters to SQL when the database has too many tasks for that.
func (s *Store) all() ([]Task, error) {
	var tasks []Task
	err := with(s.db).Find(&tasks).Error
	for i := range tasks {
		s.fill(&tasks[i])
	}
	slices.SortFunc(tasks, order)
	return tasks, err
}

// order sorts tasks by day. In a day, the tasks with a time come first,
// by time, then the others by priority, then by id.
func order(a, b Task) int {
	return cmp.Or(
		cmp.Compare(a.Date, b.Date),
		// "~" is after every time.
		cmp.Compare(cmp.Or(a.Time, "~"), cmp.Or(b.Time, "~")),
		cmp.Compare(slices.Index(Priorities(), a.Priority), slices.Index(Priorities(), b.Priority)),
		cmp.Compare(a.ID, b.ID),
	)
}

// Get returns a task with its timeline, its tags and its repeat rule.
func (s *Store) Get(id uint) (Task, error) { return s.one(s.db, id) }

// checkTexts checks the title and the description of a task.
func checkTexts(title, description string) error {
	switch {
	case title == "":
		return errors.New("title is required")
	case utf8.RuneCountInString(title) > MaxTitle:
		return fmt.Errorf("title is too long: the limit is %d characters", MaxTitle)
	case utf8.RuneCountInString(description) > MaxDescription:
		return fmt.Errorf("description is too long: the limit is %d characters", MaxDescription)
	}
	return nil
}

// checkText checks the text of an event.
func checkText(text string) error {
	if utf8.RuneCountInString(text) > MaxText {
		return fmt.Errorf("text is too long: the limit is %d characters", MaxText)
	}
	return nil
}

// parse reads the date, the time and the priority of a task as the user
// writes them, and checks the text of an event.
func (s *Store) parse(t *Task, text string) error {
	var errDate, errTime, errPriority error
	t.Date, errDate = ParseDate(t.Date, s.Today())
	t.Time, errTime = ParseTime(t.Time)
	t.Priority, errPriority = ParsePriority(t.Priority)
	return errors.Join(errDate, errTime, errPriority, checkText(text))
}

// event returns the event of a change from old to t.
func (s *Store) event(old, t Task, text string) Event {
	return Event{
		TaskID: t.ID, At: s.now().UTC(), Text: text,
		OldDate: old.Date, NewDate: t.Date,
		OldTime: old.Time, NewTime: t.Time,
		OldPriority: old.Priority, NewPriority: t.Priority,
		OldStatus: old.Status, NewStatus: t.Status,
	}
}

// subtasks returns new subtasks with the titles.
func subtasks(titles []string) ([]Subtask, error) {
	var subs []Subtask
	var errs []error
	for _, title := range titles {
		title = strings.TrimSpace(title)
		if err := checkTexts(title, ""); err != nil {
			errs = append(errs, fmt.Errorf("subtask: %w", err))
		}
		subs = append(subs, Subtask{Title: title})
	}
	return subs, errors.Join(errs...)
}

// insert creates a task with its tags, its subtasks, its first event
// and its new series, all or nothing.
func (s *Store) insert(db *gorm.DB, t *Task, text string) error {
	for _, name := range NormalizeTags(t.Tags) {
		t.TagRows = append(t.TagRows, Tag{Name: name})
	}
	t.Events = []Event{s.event(Task{}, *t, text)}
	return db.Create(t).Error
}

// Add creates an open task from the title, description, date, time,
// priority, tags, repeat rule and titles of the subtasks of t. It reads the date, the time and
// the priority as the user writes them. No date is today, or with a
// weekday rule the first such day from today on. A weekday rule counts
// from that weekday on or before the date, and the task keeps its date.
// text is an optional comment for the timeline.
func (s *Store) Add(t Task, text string) (Task, error) {
	every, unit, errRepeat := ParseEvery(t.Repeat)
	name := pin(t.Repeat)
	if strings.TrimSpace(t.Date) == "" {
		t.Date = s.Today()
		if name >= 0 {
			t.Date = pinned(day(t.Date).AddDate(0, 0, 6).Format(isoDate), name)
		}
	}
	var titles []string
	for _, sub := range t.Subtasks {
		titles = append(titles, sub.Title)
	}
	subs, errSubs := subtasks(titles)
	t = Task{
		Title: strings.TrimSpace(t.Title), Description: strings.TrimSpace(t.Description),
		Date: t.Date, Time: t.Time, Priority: t.Priority, Status: Open, Tags: t.Tags, Subtasks: subs,
	}
	text = strings.TrimSpace(text)
	if err := errors.Join(checkTexts(t.Title, t.Description), s.parse(&t, text), errRepeat, errSubs); err != nil {
		return Task{}, err
	}
	if every > 0 {
		t.Slot = pinned(t.Date, name)
		t.Series = &Series{Start: t.Slot, Every: every, Unit: unit, Time: t.Time, Priority: t.Priority}
	}
	if err := s.insert(s.db, &t, text); err != nil {
		return Task{}, err
	}
	return s.Get(t.ID)
}

// Edit replaces the title, the description and the tags of a task. The
// timeline does not record it.
func (s *Store) Edit(id uint, title, description string, tags []string) (Task, error) {
	title, description = strings.TrimSpace(title), strings.TrimSpace(description)
	if err := checkTexts(title, description); err != nil {
		return Task{}, err
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		t, err := s.one(tx, id)
		if err != nil {
			return err
		}
		if err := tx.Where("task_id = ?", id).Delete(&Tag{}).Error; err != nil {
			return err
		}
		t.Title, t.Description, t.TagRows = title, description, nil
		for _, name := range NormalizeTags(tags) {
			t.TagRows = append(t.TagRows, Tag{Name: name})
		}
		return tx.Select("Title", "Description", "TagRows").Updates(&t).Error
	})
	if err != nil {
		return Task{}, err
	}
	return s.Get(id)
}

// Change records a comment, a move, another time or priority, or
// another status: one event with the text and the old and new values,
// together with the task or not at all. A done or cancelled task takes
// comments, and other values only with or after its reopen. Closing the
// current task of a series creates the next one, which the task has in
// Next.
func (s *Store) Change(id uint, c Change) (Task, error) {
	text := strings.TrimSpace(c.Text)
	var next Task
	err := s.db.Transaction(func(tx *gorm.DB) error {
		old, err := s.one(tx, id)
		if err != nil {
			return err
		}
		t := old
		for _, value := range []struct {
			field *string
			value *string
		}{{&t.Date, c.Date}, {&t.Time, c.Time}, {&t.Priority, c.Priority}, {&t.Status, c.Status}} {
			if value.value != nil {
				*value.field = *value.value
			}
		}
		if err := s.parse(&t, text); err != nil {
			return err
		}
		moved := t.Date != old.Date || t.Time != old.Time || t.Priority != old.Priority
		switch {
		case !slices.Contains(Statuses(), t.Status):
			return fmt.Errorf("invalid status %q: use one of %s", t.Status, strings.Join(Statuses(), ", "))
		case text == "" && !moved && t.Status == old.Status:
			return fmt.Errorf("%w: give a text, a date, a time, a priority or a status", ErrNoChange)
		case moved && old.Status != Open && t.Status != Open:
			return fmt.Errorf("the task is %s: reopen it to change its date, time or priority", old.Status)
		}
		t.Events = []Event{s.event(old, t, text)}
		if err := tx.Select("Date", "Time", "Priority", "Status", "Events").Updates(&t).Error; err != nil {
			return err
		}
		if old.Status != Open || t.Status == Open || !t.Current() {
			return nil
		}
		// The next occurrence: the first slot after the slot and the date
		// of the closed one, and not before today. A series stops at the
		// last date.
		slot := t.Series.slot(t.Series.after(max(t.Slot, t.Date), s.Today()))
		if tooLate(slot) {
			return nil
		}
		next = Task{
			Title: t.Title, Description: t.Description, Tags: t.Tags,
			Date: slot, Slot: slot, Time: t.Series.Time, Priority: t.Series.Priority,
			Status: Open, SeriesID: t.SeriesID, Subtasks: t.fresh(),
		}
		return s.insert(tx, &next, "")
	})
	if err != nil {
		return Task{}, err
	}
	t, err := s.Get(id)
	if next.ID != 0 && err == nil {
		next, err = s.Get(next.ID)
		t.Next = &next
	}
	return t, err
}

// current returns the task with the last slot of the series.
func (sr Series) current() Task {
	var current Task
	for _, t := range sr.Tasks {
		if t.Slot > current.Slot {
			current = t
		}
	}
	return current
}

// Repeat sets the repeat rule of a task, as ParseEvery reads it, and
// records it in the timeline. Only the open, current task of a series
// and an open task without a series take a rule, so the event is on the
// task that the rule changes. The series counts from the slot of the
// task from now on, or with a weekday rule from that weekday on or
// before its date, and its next tasks get the time and the priority of
// the task. The rule "none" ends the series and keeps its tasks.
func (s *Store) Repeat(id uint, rule string) (Task, error) {
	every, unit, err := ParseEvery(rule)
	if err != nil {
		return Task{}, err
	}
	name := pin(rule)
	err = s.db.Transaction(func(tx *gorm.DB) error {
		t, err := s.one(tx, id)
		if err != nil {
			return err
		}
		repeat := Describe(every, unit)
		switch {
		case repeat == t.Repeat && (name < 0 || day(t.Series.Start).Weekday() == name):
			return fmt.Errorf("%w: the task repeats %s", ErrNoChange, repeat)
		case t.Series != nil && !t.Current():
			return fmt.Errorf("task %d is a past occurrence: change the repeat on task %d", id, t.Series.current().ID)
		case t.Status != Open:
			return fmt.Errorf("the task is %s: reopen it to change its repeat", t.Status)
		}
		if name >= 0 {
			repeat = "every " + strings.ToLower(name.String())
		}
		event := s.event(t, t, "")
		event.OldRepeat, event.NewRepeat = t.Repeat, repeat
		t.Events = []Event{event}
		if every == 0 {
			// The database takes the series away from its other tasks.
			err = tx.Delete(t.Series).Error
			t.SeriesID = nil
		} else {
			series := Series{Start: pinned(t.Date, name), Every: every, Unit: unit, Time: t.Time, Priority: t.Priority}
			if t.Series == nil {
				t.Slot = series.Start
			} else if series.ID = t.Series.ID; name < 0 {
				series.Start = t.Slot
			}
			err = tx.Save(&series).Error
			t.SeriesID = &series.ID
		}
		if err != nil {
			return err
		}
		return tx.Select("SeriesID", "Slot", "Events").Updates(&t).Error
	})
	if err != nil {
		return Task{}, err
	}
	return s.Get(id)
}

// Reason gives the reason of the last move of a task afterwards: the
// text of that event, which must be empty.
func (s *Store) Reason(id uint, text string) (Task, error) {
	t, err := s.Get(id)
	if err != nil {
		return Task{}, err
	}
	text = strings.TrimSpace(text)
	var move Event
	for _, event := range t.Events {
		if event.Moved() {
			move = event
		}
	}
	switch {
	case text == "":
		return Task{}, errors.New("give the reason of the move")
	case checkText(text) != nil:
		return Task{}, checkText(text)
	case move.ID == 0:
		return Task{}, fmt.Errorf("task %d has no move: add the text as a comment", id)
	case move.Text != "":
		return Task{}, fmt.Errorf("the last move of task %d already has a reason: add the text as a comment", id)
	}
	if err := s.db.Model(&move).Update("text", text).Error; err != nil {
		return Task{}, err
	}
	return s.Get(id)
}

// Checklist is a change of the subtasks of a task. The numbers count
// the subtasks from 1, in the list as it is before the change.
type Checklist struct {
	// Add has the titles of new subtasks, for the end of the list.
	Add                  []string
	Done, Undone, Remove []int
}

// Subtasks changes the to-do list inside a task, with all of c or with
// none of it. The timeline does not record it.
func (s *Store) Subtasks(id uint, c Checklist) (Task, error) {
	added, errAdd := subtasks(c.Add)
	err := s.db.Transaction(func(tx *gorm.DB) error {
		t, err := s.one(tx, id)
		if err != nil {
			return err
		}
		if len(c.Add)+len(c.Done)+len(c.Undone)+len(c.Remove) == 0 {
			return fmt.Errorf("%w: give a subtask to add, finish, open or remove", ErrNoChange)
		}
		errs := []error{errAdd}
		each := func(numbers []int, do func(*Subtask)) {
			for _, number := range numbers {
				if number < 1 || number > len(t.Subtasks) {
					errs = append(errs, fmt.Errorf("task %d has no subtask %d", id, number))
					continue
				}
				do(&t.Subtasks[number-1])
			}
		}
		var remove []uint
		each(c.Done, func(sub *Subtask) { sub.Done = true })
		each(c.Undone, func(sub *Subtask) { sub.Done = false })
		each(c.Remove, func(sub *Subtask) { remove = append(remove, sub.ID) })
		if err := errors.Join(errs...); err != nil {
			return err
		}
		for _, sub := range added {
			sub.TaskID = id
			t.Subtasks = append(t.Subtasks, sub)
		}
		if err := tx.Save(&t.Subtasks).Error; err != nil {
			return err
		}
		return tx.Where("id IN ?", remove).Delete(&Subtask{}).Error
	})
	if err != nil {
		return Task{}, err
	}
	return s.Get(id)
}

// Update is all that one call changes in a task: the values of Change,
// the texts and the tags of Edit, the rule of Repeat and the reason of
// Reason. A nil value stays as it is.
type Update struct {
	Change
	Title, Description *string
	// Tags are all the tags of the task. Nil keeps the ones it has.
	Tags   []string
	Repeat *string
	// MoveReason is the reason of the last move, given afterwards.
	MoveReason string
}

// Update changes a task with all the values of u or with none of them.
// The same repeat rule again is not an error. The task has in Next the
// occurrence that the change created.
func (s *Store) Update(id uint, u Update) (Task, error) {
	var rule string
	if u.Repeat != nil {
		rule = *u.Repeat
	}
	every, _, errRule := ParseEvery(rule)
	var next *Task
	err := s.Atomic(func(s *Store) error {
		old, err := s.Get(id)
		if err = errors.Join(err, errRule); err != nil {
			return err
		}
		repeat := func() error {
			if _, err := s.Repeat(id, rule); !errors.Is(err, ErrNoChange) {
				return err
			}
			return nil
		}
		// The end of a series comes first: closing its task then creates
		// no next one.
		if u.Repeat != nil && every == 0 {
			if err := repeat(); err != nil {
				return err
			}
		}
		edit := u.Title != nil || u.Description != nil || u.Tags != nil
		if edit {
			tags := old.Tags
			if u.Tags != nil {
				tags = u.Tags
			}
			if _, err := s.Edit(id, *cmp.Or(u.Title, &old.Title), *cmp.Or(u.Description, &old.Description), tags); err != nil {
				return err
			}
		}
		// A call without a value gets the error of Change.
		if u.Change != (Change{}) || (!edit && u.Repeat == nil && u.MoveReason == "") {
			changed, err := s.Change(id, u.Change)
			if err != nil {
				return err
			}
			next = changed.Next
		}
		if u.MoveReason != "" {
			if _, err := s.Reason(id, u.MoveReason); err != nil {
				return err
			}
		}
		// A new rule comes last: it counts from the new date.
		if u.Repeat != nil && every > 0 {
			return repeat()
		}
		return nil
	})
	if err != nil {
		return Task{}, err
	}
	t, err := s.Get(id)
	t.Next = next
	return t, err
}

// Delete removes a task with its tags and its timeline. The series of
// the task ends when the task is its current one; its finished tasks
// stay.
func (s *Store) Delete(id uint) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		t, err := s.one(tx, id)
		if err != nil {
			return err
		}
		if t.Current() {
			if err := tx.Delete(t.Series).Error; err != nil {
				return err
			}
		}
		// The database deletes the tags and the events with the task.
		return tx.Delete(&Task{}, id).Error
	})
}

// View returns the tasks of the days from one date to another, with the
// later occurrences of each series whose current task is open.
func (s *Store) View(from, to string) (View, error) {
	today := s.Today()
	from, errFrom := ParseDate(from, today)
	to, errTo := ParseDate(to, today)
	if err := errors.Join(errFrom, errTo); err != nil {
		return View{}, err
	}
	if from > to {
		return View{}, fmt.Errorf("invalid range: %s is after %s", from, to)
	}
	tasks, err := s.all()
	if err != nil {
		return View{}, err
	}
	view := View{From: from, To: to, Today: today}
	byDate := map[string][]Task{}
	current := map[uint]Task{}
	for _, t := range tasks {
		switch {
		case t.Date >= from && t.Date <= to:
			byDate[t.Date] = append(byDate[t.Date], t)
		case t.Overdue && from <= today && today <= to:
			view.Overdue = append(view.Overdue, t)
		}
		if t.SeriesID != nil && t.Slot > current[*t.SeriesID].Slot {
			current[*t.SeriesID] = t
		}
	}
	for _, t := range current {
		if t.Status != Open {
			continue
		}
		index := t.Series.after(max(t.Slot, t.Date), today)
		for slot := t.Series.slot(index); !tooLate(slot) && slot <= to; slot = t.Series.slot(index) {
			if slot >= from {
				projected := t
				projected.Date, projected.Slot, projected.Time, projected.Priority = slot, slot, t.Series.Time, t.Series.Priority
				projected.Projected, projected.Overdue, projected.Events, projected.Moves = true, false, nil, 0
				projected.Subtasks = t.fresh()
				byDate[slot] = append(byDate[slot], projected)
			}
			index++
		}
	}
	for date := from; date <= to; date = day(date).AddDate(0, 0, 1).Format(isoDate) {
		slices.SortFunc(byDate[date], order)
		view.Days = append(view.Days, DayTasks{Date: date, Tasks: byDate[date]})
	}
	return view, nil
}

// fold returns a text in lower case and without accents.
func fold(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(text))
}

// matches reports whether every word is in one of the texts.
func matches(words []string, texts ...string) bool {
	all := fold(strings.Join(texts, " "))
	return !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(all, word) })
}

// Search returns the tasks of all statuses where every word of text is
// in the title, the description, a tag, the text of an event or the
// title of a subtask, without
// regard to case and accents. A tag keeps only the tasks that have it,
// also without regard to accents.
func (s *Store) Search(text, tag string) ([]Task, error) {
	tasks, err := s.all()
	words, tags := strings.Fields(fold(text)), NormalizeTags([]string{fold(tag)})
	return slices.DeleteFunc(tasks, func(t Task) bool {
		texts := append([]string{t.Title, t.Description}, t.Tags...)
		for _, event := range t.Events {
			texts = append(texts, event.Text)
		}
		for _, sub := range t.Subtasks {
			texts = append(texts, sub.Title)
		}
		return !matches(words, texts...) || (len(tags) > 0 && !slices.ContainsFunc(t.Tags, func(name string) bool { return fold(name) == tags[0] }))
	}), err
}

// History returns the events with the title of their task, the oldest
// first. A range keeps the events recorded in it and the ones whose old
// date is in it; from and to are optional. text keeps the events where
// every word is in the text of the event or in the title. moved keeps
// the events that changed the date.
func (s *Store) History(from, to, text string, moved bool) ([]Event, error) {
	var errFrom, errTo error
	if from != "" {
		from, errFrom = ParseDate(from, s.Today())
	}
	if to != "" {
		to, errTo = ParseDate(to, s.Today())
	}
	tasks, err := s.all()
	if err := errors.Join(errFrom, errTo, err); err != nil {
		return nil, err
	}
	inRange := func(date string) bool { return date != "" && date >= from && (to == "" || date <= to) }
	words := strings.Fields(fold(text))
	var events []Event
	for _, t := range tasks {
		for _, event := range t.Events {
			recorded := event.At.In(s.now().Location()).Format(isoDate)
			if (inRange(recorded) || inRange(event.OldDate)) && matches(words, event.Text, t.Title) && (event.Moved() || !moved) {
				event.Title = t.Title
				events = append(events, event)
			}
		}
	}
	slices.SortFunc(events, func(a, b Event) int { return cmp.Compare(a.ID, b.ID) })
	return events, nil
}
