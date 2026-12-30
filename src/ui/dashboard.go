package ui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"planus/src/task"
)

// The screens of the dashboard.
const (
	onList = iota
	onDetails
	onForm
	onConfirm
	onSearch
	onSubtask
)

var (
	units = []string{task.Day, task.Week, task.Month}
	// steps is the months and the days from a period to the next one.
	steps = map[string][2]int{task.Day: {0, 1}, task.Week: {0, 7}, task.Month: {1, 0}}
	// The most needed keys are first: a small window cuts the last ones.
	helps = []string{
		"q quit · ↑/↓ move · enter open · a add · e edit · c comment/move · d done · x cancel · r reopen · D delete · / search · tab/1/2/3 view · ←/→ period · t today · esc leave search",
		"esc back · q quit · ↑/↓ scroll · s add subtask · tab next subtask · space check · X remove subtask",
		"esc cancel · ctrl+s save · ctrl+u clear field · tab/↑/↓ field · enter next, save on the last",
		"y delete · any other key keeps it",
		"enter search · esc cancel",
		"enter add · esc done",
	}
)

// model is the dashboard: the tasks of a period or of a search, with
// the details of a task, the form and the questions over it.
type model struct {
	store *task.Store
	// unit and date give the period. query is the search, when not empty.
	unit, date, query string
	heading, empty    string
	secs              []section
	rows              []task.Task
	cursor            int
	width, height     int
	screen            int
	// detail is the task of the details, banner a line over it and sub
	// the subtask under the cursor.
	detail  task.Task
	banner  string
	sub     int
	details []string
	top     int
	form    form
	// alone is a form opened without the dashboard: leaving it quits.
	alone bool
	// search is the input of the search and of a new subtask.
	search textinput.Model
	// ask is the question before a delete.
	ask    string
	status string
	failed bool
}

func newModel(store *task.Store, open string, id uint) (model, error) {
	m := model{store: store, unit: task.Day, date: store.Today(), width: 80, height: 24, alone: open != "", search: textinput.New()}
	err := m.load()
	if err == nil && m.alone {
		err = m.open(open, id)
	}
	return m, err
}

// load reads the tasks of the period or of the search. An error keeps
// the tasks that are on the screen.
func (m *model) load() error {
	if m.query != "" {
		found, err := m.store.Search(m.query, "")
		if err != nil {
			return err
		}
		m.heading, m.empty, m.secs = fmt.Sprintf("Search %q", m.query), "No tasks found.", []section{{tasks: found, dated: true}}
	} else {
		v, err := m.store.View(task.Range(m.unit, m.date))
		if err != nil {
			return err
		}
		m.heading, m.empty, m.secs = heading(v, m.unit), "Nothing planned.", sections(v, m.unit)
	}
	m.rows = nil
	for _, s := range m.secs {
		m.rows = append(m.rows, s.tasks...)
	}
	m.move(0)
	return nil
}

// move takes the cursor to another task.
func (m *model) move(by int) { m.cursor = max(0, min(len(m.rows)-1, m.cursor+by)) }

// note shows the result of an action: its error, or what it did.
func (m *model) note(err error, done string) {
	m.status, m.failed = done, err != nil
	if err != nil {
		m.status = err.Error()
	}
}

// open starts a form.
func (m *model) open(kind string, id uint) error {
	f, err := newForm(m.store, kind, id, inputDate(m.date))
	if err == nil {
		f.resize(m.width)
		m.form, m.screen = f, onForm
	}
	return err
}

// show draws the task of the details again.
func (m *model) show() {
	m.details = details(m.detail, m.sub)
	if m.banner != "" {
		m.details = append([]string{m.banner, ""}, m.details...)
	}
}

// checklist changes the subtasks of the task of the details.
func (m *model) checklist(c task.Checklist, done string) {
	t, err := m.store.Subtasks(m.detail.ID, c)
	m.note(err, done)
	if err == nil {
		m.detail, m.sub = t, max(0, min(m.sub, len(t.Subtasks)-1))
		m.show()
	}
}

// input opens the line that takes a text.
func (m model) input(screen int, prompt string) (tea.Model, tea.Cmd) {
	m.screen, m.search.Prompt = screen, prompt
	m.search.SetValue("")
	return m, m.search.Focus()
}

// help is the keys of the screen, in the lines that the window gives.
// A line breaks between two keys, not inside one.
func (m model) help() string {
	lines := []string{""}
	for _, item := range strings.Split(helps[m.screen], " · ") {
		last := &lines[len(lines)-1]
		switch {
		case *last == "":
			*last = item
		case lipgloss.Width(*last+" · "+item) <= m.width:
			*last += " · " + item
		default:
			lines = append(lines, item)
		}
	}
	return styleDim.MaxWidth(m.width).Render(strings.Join(lines[:min(len(lines), max(1, m.height/4))], "\n"))
}

// room is the lines of the window for the tasks.
func (m model) room() int { return max(1, m.height-2-lipgloss.Height(m.help())) }

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = size.Width, size.Height
		m.form.resize(m.width)
		return m, nil
	}
	press, isKey := msg.(tea.KeyPressMsg)
	key := press.String()
	if isKey {
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		m.status, m.failed = "", false
	}
	switch m.screen {
	case onForm:
		return m.updateForm(msg)
	case onSearch:
		return m.updateSearch(msg, key)
	case onSubtask:
		return m.updateSubtask(msg, key)
	}
	if !isKey {
		return m, nil
	}
	switch m.screen {
	case onDetails:
		return m.updateDetails(key)
	case onConfirm:
		m.screen = onList
		if key == "y" {
			t := m.rows[m.cursor]
			m.note(m.store.Delete(t.ID), t.Title+": deleted")
			m.reload()
		}
		return m, nil
	}
	return m.updateList(key)
}

// reload reads the tasks again after a change, and shows its error
// when the action before had none.
func (m *model) reload() {
	if err := m.load(); err != nil && !m.failed {
		m.note(err, "")
	}
}

func (m model) updateForm(msg tea.Msg) (tea.Model, tea.Cmd) {
	action, cmd := m.form.update(msg)
	if action == "save" {
		m.form.err = ""
		if err := m.form.save(m.store); err != nil {
			m.form.err = err.Error()
			return m, nil
		}
		m.note(nil, "Saved")
	}
	if action != "" {
		if m.alone {
			return m, tea.Quit
		}
		m.screen = onList
		m.reload()
	}
	return m, cmd
}

func (m model) updateSearch(msg tea.Msg, key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc":
		m.screen = onList
	case "enter":
		m.screen, m.query, m.cursor = onList, strings.TrimSpace(m.search.Value()), 0
		m.reload()
		if m.failed {
			m.query = ""
		}
	default:
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return m, cmd
	}
	return m, nil
}

// updateSubtask takes the title of a new subtask. Each enter adds one,
// and an empty title ends.
func (m model) updateSubtask(msg tea.Msg, key string) (tea.Model, tea.Cmd) {
	title := strings.TrimSpace(m.search.Value())
	switch {
	case key == "esc" || (key == "enter" && title == ""):
		m.screen = onDetails
	case key == "enter":
		m.checklist(task.Checklist{Add: []string{title}}, title+": added")
		m.search.SetValue("")
		if m.failed {
			m.screen = onDetails
		}
	default:
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m model) updateDetails(key string) (tea.Model, tea.Cmd) {
	subs := m.detail.Subtasks
	switch key {
	case "q":
		return m, tea.Quit
	case "esc":
		m.screen = onList
		m.reload()
	case "s":
		return m.input(onSubtask, "+ ")
	case "tab":
		m.sub = (m.sub + 1) % max(1, len(subs))
		m.show()
	case "space", "X":
		if len(subs) == 0 {
			break
		}
		sub, number := subs[m.sub], []int{m.sub + 1}
		switch {
		case key == "X":
			m.checklist(task.Checklist{Remove: number}, sub.Title+": removed")
		case sub.Done:
			m.checklist(task.Checklist{Undone: number}, sub.Title+": open")
		default:
			m.checklist(task.Checklist{Done: number}, sub.Title+": done")
		}
	case "up", "k":
		m.top--
	case "down", "j":
		m.top++
	}
	m.top = max(0, min(len(m.details)-m.room(), m.top))
	return m, nil
}

// period handles the keys that leave a search and change the period.
func (m *model) period(key string) bool {
	by := 0
	switch key {
	case "esc":
	case "tab":
		m.unit = units[(slices.Index(units, m.unit)+1)%len(units)]
	case "1", "2", "3":
		m.unit = units[key[0]-'1']
	case "t":
		m.date = m.store.Today()
	case "left":
		by = -1
	case "right":
		by = 1
	default:
		return false
	}
	// The count starts on the first day: a month after the 31st is the
	// next month.
	from, _ := task.Range(m.unit, m.date)
	if by != 0 {
		m.date = day(from).AddDate(0, by*steps[m.unit][0], by*steps[m.unit][1]).Format("2006-01-02")
	}
	return true
}

func (m model) updateList(key string) (tea.Model, tea.Cmd) {
	before := m
	if m.period(key) {
		m.query = ""
		if err := m.load(); err != nil {
			before.note(err, "")
			return before, nil
		}
		return m, nil
	}
	switch key {
	case "q":
		return m, tea.Quit
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "a":
		m.note(m.open("add", 0), "")
	case "/":
		return m.input(onSearch, "/ ")
	}
	if len(m.rows) == 0 || !slices.Contains([]string{"enter", "e", "c", "d", "x", "r", "D"}, key) {
		return m, nil
	}
	// A projected line has the id of the current task of its series: it
	// can open that task, and says so, but not change it.
	t := m.rows[m.cursor]
	full, err := m.store.Get(t.ID)
	if err != nil {
		m.note(err, "")
		return m, nil
	}
	later := fmt.Sprintf("task %d, due %s", t.ID, showDate(full.Date))
	switch key {
	case "enter":
		m.detail, m.banner, m.sub, m.top, m.screen = full, "", 0, 0, onDetails
		if t.Projected {
			m.banner = styleOverdue.Render("Later repeat: this is " + later)
		}
		m.show()
		return m, nil
	case "e", "c":
		m.note(m.open(map[string]string{"e": "edit", "c": "comment"}[key], t.ID), "")
		if t.Projected && !m.failed {
			m.form.title += " · later repeat: this is " + later
		}
		return m, nil
	}
	if t.Projected {
		m.status, m.failed = "Later repeat: act on "+later, true
		return m, nil
	}
	switch key {
	case "d", "x", "r":
		status := map[string]string{"d": task.Done, "x": task.Cancelled, "r": task.Open}[key]
		_, err := m.store.Change(t.ID, task.Change{Status: &status})
		m.note(err, t.Title+": "+status)
		m.reload()
	case "D":
		m.screen, m.ask = onConfirm, fmt.Sprintf("Delete %q?", t.Title)
		// The store ends the series with its current task: the last slot.
		if full.Series != nil && !slices.ContainsFunc(full.Series.Tasks, func(other task.Task) bool { return other.Slot > full.Slot }) {
			m.ask += fmt.Sprintf(" This also ends its repeat (%s).", t.Repeat)
		}
	}
	return m, nil
}

func (m model) View() tea.View {
	tabs := styleTitle.Render("Planus") + " "
	for i, unit := range units {
		label := fmt.Sprintf("%d %s%s", i+1, strings.ToUpper(unit[:1]), unit[1:])
		if unit == m.unit && m.query == "" {
			tabs += " " + styleTab.Render("["+label+"]")
		} else {
			tabs += " " + styleDim.Render(" "+label+" ")
		}
	}
	if m.query != "" {
		tabs += " " + styleTab.Render("[/ Search]")
	}
	body, at := page(m.heading, m.secs, m.empty, m.cursor, m.width)
	switch m.screen {
	case onDetails, onSubtask:
		body, at = m.details, m.top+m.room()-1
	case onForm:
		body, at = m.form.view(m.width)
	}
	// The window follows the cursor, and has no empty line while the
	// text has more lines.
	room := m.room()
	top := max(0, min(at-room+1, len(body)-room))
	body = append(slices.Clone(body[top:min(len(body), top+room)]), make([]string, room)...)[:room]

	status := m.status
	switch {
	case m.screen == onSearch || m.screen == onSubtask:
		status = m.search.View()
	case m.screen == onConfirm:
		status = styleOverdue.Render(m.ask + " y/n")
	case m.failed:
		status = styleError.Render("✗ " + strings.ReplaceAll(status, "\n", "; "))
	case status != "":
		status = styleDone.Render("✓ " + status)
	}
	lines := append(append([]string{tabs}, body...), status)
	for i, line := range lines {
		lines[i] = lipgloss.NewStyle().MaxWidth(m.width).Render(line)
	}
	view := tea.NewView(strings.Join(lines, "\n") + "\n" + m.help())
	view.AltScreen = true
	return view
}
