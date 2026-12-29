// Package ui draws Planus in the terminal: the views, a task with its
// timeline, and the dashboard with its forms.
package ui

import (
	"cmp"
	"fmt"
	"io"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"planus/src/task"
)

// day reads a YYYY-MM-DD date.
func day(date string) time.Time {
	parsed, _ := time.Parse(time.DateOnly, date)
	return parsed
}

// showDate returns a YYYY-MM-DD date as "Tue 29/12/2026".
func showDate(date string) string { return day(date).Format("Mon 02/01/2006") }

// section is a group of tasks under a title. dated shows the date of
// each task, for a group with tasks of several days.
type section struct {
	title string
	tasks []task.Task
	dated bool
}

// heading names the period of a view.
func heading(v task.View, unit string) string {
	switch unit {
	case task.Week:
		return showDate(v.From) + " - " + showDate(v.To)
	case task.Month:
		return day(v.From).Format("January 2006")
	}
	return showDate(v.From)
}

// sections returns the overdue tasks, then each day that has tasks.
func sections(v task.View, unit string) []section {
	var secs []section
	if len(v.Overdue) > 0 {
		secs = append(secs, section{title: "Overdue", tasks: v.Overdue, dated: true})
	}
	for _, d := range v.Days {
		title := showDate(d.Date)
		if d.Date == v.Today {
			title += " · today"
			if unit == task.Day {
				title = "Today"
			}
		}
		if len(d.Tasks) > 0 {
			secs = append(secs, section{title: title, tasks: d.Tasks})
		}
	}
	return secs
}

// line draws one task: id, mark, date, time, priority, title, tags and
// repeat rule. A width above 0 cuts a title that is too long for it.
func line(t task.Task, dated bool, width int) string {
	mark, style, plain := "[ ]", styleBold, lipgloss.NewStyle()
	switch {
	case t.Projected:
		mark, style, plain = "[~]", styleDim, styleDim
	case t.Status == task.Done:
		mark, style, plain = "[x]", styleDone, styleDim
	case t.Status == task.Cancelled:
		mark, style, plain = "[-]", styleDim, styleDim
	case t.Overdue:
		mark, style = "[!]", styleOverdue
	}
	parts := []string{fmt.Sprintf("%3d", t.ID), style.Render(mark)}
	if dated {
		parts = append(parts, showDate(t.Date))
	}
	head := strings.Join(append(parts, fmt.Sprintf("%-5s", t.Time), stylePriority[t.Priority].Render(fmt.Sprintf("%-6s", t.Priority))), " ") + " "
	tail := ""
	for _, tag := range t.Tags {
		tail += " " + styleAccent.Render("#"+tag)
	}
	if t.Repeat != "none" {
		tail += " " + styleDim.Render("("+t.Repeat+")")
	}
	// The title keeps 12 columns at least, and the tags what is left.
	title := t.Title
	if room := max(12, width-lipgloss.Width(head+tail)); width > 0 && lipgloss.Width(title) > room {
		title = strings.TrimRight(lipgloss.NewStyle().MaxWidth(room-1).Render(title), " ") + "…"
	}
	return head + plain.Render(title) + tail
}

// page returns the lines of a heading and its sections, or the empty
// text when they have no task, and the line of the task under the
// cursor. No task is under the cursor -1. A width above 0 is the one of
// the window.
func page(heading string, secs []section, empty string, cursor, width int) (lines []string, at int) {
	lines = []string{styleTitle.Render(heading)}
	count := 0
	for _, s := range secs {
		if s.title != "" {
			lines = append(lines, "", styleBold.Render(s.title))
		}
		for _, t := range s.tasks {
			prefix := "  "
			if count == cursor {
				prefix, at = styleAccent.Render("❯ "), len(lines)
			}
			lines = append(lines, prefix+line(t, s.dated, width-2))
			count++
		}
	}
	if count == 0 {
		lines = append(lines, "", styleDim.Render(empty))
	}
	return lines, at
}

// View draws the tasks of a day, a week or a month: unit is task.Day,
// task.Week or task.Month.
func View(v task.View, unit string) string {
	lines, _ := page(heading(v, unit), sections(v, unit), "Nothing planned.", -1, 0)
	return strings.Join(lines, "\n")
}

// List draws tasks of several days, for example the result of a search.
func List(tasks []task.Task) string {
	lines, _ := page("", []section{{tasks: tasks, dated: true}}, "No tasks found.", -1, 0)
	return strings.TrimPrefix(strings.Join(lines[1:], "\n"), "\n")
}

// Task draws one task with its timeline.
func Task(t task.Task) string {
	status := t.Status
	if t.Overdue {
		status += ", overdue"
	}
	var tags []string
	for _, tag := range t.Tags {
		tags = append(tags, "#"+tag)
	}
	lines := []string{styleTitle.Render(fmt.Sprintf("#%d %s", t.ID, t.Title))}
	for _, row := range [][2]string{
		{"Status", status}, {"Date", strings.TrimSpace(showDate(t.Date) + " " + t.Time)}, {"Priority", stylePriority[t.Priority].Render(t.Priority)},
		{"Tags", strings.Join(tags, " ")}, {"Repeat", t.Repeat}, {"Description", t.Description},
	} {
		if row[1] != "" {
			lines = append(lines, styleDim.Render(fmt.Sprintf("%-13s", row[0]))+row[1])
		}
	}
	lines = append(lines, "", styleBold.Render("Timeline"))
	for _, e := range t.Events {
		created := e.OldStatus == ""
		text := "Changed"
		if created {
			text = "Created"
		}
		lines = append(lines, "  "+styleDim.Render(e.At.Local().Format("02/01/2006 15:04"))+"  "+cmp.Or(e.Text, text))
		for _, value := range [][3]string{
			{"date", showDate(e.OldDate), showDate(e.NewDate)},
			{"time", cmp.Or(e.OldTime, "none"), cmp.Or(e.NewTime, "none")},
			{"priority", e.OldPriority, e.NewPriority},
			{"status", e.OldStatus, e.NewStatus},
			{"repeat", e.OldRepeat, e.NewRepeat},
		} {
			if !created && value[1] != value[2] {
				lines = append(lines, strings.Repeat(" ", 20)+styleAccent.Render(value[0]+" "+value[1]+" -> "+value[2]))
			}
		}
	}
	return strings.Join(lines, "\n")
}

// Run opens the dashboard and returns when the user leaves it. open is
// "" for the dashboard, or "add", "edit" or "comment" to start on that
// form; id is the task of edit and comment.
func Run(store *task.Store, in io.Reader, out io.Writer, open string, id uint) error {
	m, err := newModel(store, open, id)
	if err != nil {
		return err
	}
	// The size is for an output that is not a terminal: a terminal gives
	// its own.
	_, err = tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithWindowSize(m.width, m.height)).Run()
	return err
}
