package task

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	isoDate = "2006-01-02"
	// minDate and maxDate are the first and last days that Planus takes.
	minDate = "1970-01-01"
	maxDate = "2200-12-31"
)

// tooLate reports whether a date is after maxDate. A year of five digits
// sorts before one of four, so the length finds it.
func tooLate(date string) bool { return len(date) > len(maxDate) || date > maxDate }

// Format returns a YYYY-MM-DD date in a layout of the time package:
// "Monday" gives its weekday and "Mon 02/01/2006" gives 'Fri 01/01/2027'.
func Format(date, layout string) string { return day(date).Format(layout) }

// day reads a YYYY-MM-DD date. An invalid date gives the zero time.
func day(date string) time.Time {
	parsed, _ := time.Parse(isoDate, date)
	return parsed
}

// weekday reads the name of a weekday or its first three letters.
func weekday(name string) (time.Weekday, bool) {
	for d := time.Sunday; d <= time.Saturday; d++ {
		if full := strings.ToLower(d.String()); name == full || name == full[:3] {
			return d, true
		}
	}
	return 0, false
}

// ParseDate reads a date and returns it as YYYY-MM-DD. It accepts today,
// tomorrow, yesterday, YYYY-MM-DD, DD/MM/YYYY and a weekday ("friday",
// "fri", "next friday"), which is the first such day after today. A date
// that the user writes has a year from 1970 to 2200.
func ParseDate(text, today string) (string, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	base := day(today)
	if offset := slices.Index([]string{"yesterday", "today", "tomorrow"}, text); offset >= 0 {
		return base.AddDate(0, 0, offset-1).Format(isoDate), nil
	}
	for _, layout := range []string{isoDate, "2/1/2006"} {
		if date, err := time.Parse(layout, text); err == nil {
			if iso := date.Format(isoDate); iso >= minDate && !tooLate(iso) {
				return iso, nil
			}
			return "", fmt.Errorf("invalid date %q: the year must be from 1970 to 2200", text)
		}
	}
	if name, ok := weekday(strings.TrimPrefix(text, "next ")); ok {
		ahead := (int(name)-int(base.Weekday())+6)%7 + 1
		return base.AddDate(0, 0, ahead).Format(isoDate), nil
	}
	return "", fmt.Errorf(`invalid date %q: use YYYY-MM-DD, DD/MM/YYYY, "today", "tomorrow" or a weekday`, text)
}

// ParseTime reads a time of day and returns it as HH:MM. An empty text
// is no time.
func ParseTime(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	parsed, err := time.Parse("15:04", text)
	if err != nil {
		return "", fmt.Errorf("invalid time %q: use HH:MM", text)
	}
	return parsed.Format("15:04"), nil
}

// ParsePriority reads a priority. An empty text is Medium.
func ParsePriority(text string) (string, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" {
		return Medium, nil
	}
	if !slices.Contains(Priorities(), text) {
		return "", fmt.Errorf("invalid priority %q: use one of %s", text, strings.Join(Priorities(), ", "))
	}
	return text, nil
}

var (
	everyPattern = regexp.MustCompile(`^(?:every\s+)?(\d+)?\s*(day|week|month|year)s?$`)
	everyWords   = map[string]string{"daily": Day, "weekly": Week, "monthly": Month, "yearly": Year}
)

// ParseEvery reads a repeat rule: "day", "2 weeks", "every 3 months",
// "weekly", or a weekday ("friday", "every friday"), which is every week
// on that day. An empty text or "none" is no repeat: zero and an empty
// unit.
func ParseEvery(text string) (every int, unit string, err error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" || text == "none" {
		return 0, "", nil
	}
	if pin(text) >= 0 {
		return 1, Week, nil
	}
	if unit, ok := everyWords[text]; ok {
		return 1, unit, nil
	}
	found := everyPattern.FindStringSubmatch(text)
	if found == nil {
		return 0, "", fmt.Errorf(`invalid repeat %q: use for example "day", "2 weeks", "month", "friday" or "none"`, text)
	}
	every = 1
	if found[1] != "" {
		every, err = strconv.Atoi(found[1])
		if err != nil || every < 1 || every > MaxEvery {
			return 0, "", fmt.Errorf("invalid repeat %q: the number must be from 1 to %d", text, MaxEvery)
		}
	}
	return every, found[2], nil
}

// pin returns the weekday of a weekday rule, or -1 for another rule.
func pin(rule string) time.Weekday {
	if name, ok := weekday(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(rule)), "every ")); ok {
		return name
	}
	return -1
}

// pinned returns the last day with the weekday that is not after the
// date. Without a weekday, it is the date.
func pinned(date string, name time.Weekday) string {
	if name < 0 {
		return date
	}
	last := day(date)
	return last.AddDate(0, 0, -(int(last.Weekday())-int(name)+7)%7).Format(isoDate)
}

// Describe returns a repeat rule in words: "every month", "every 2
// weeks", or "none" for no repeat. ParseEvery reads it back.
func Describe(every int, unit string) string {
	switch {
	case every <= 0:
		return "none"
	case every == 1:
		return "every " + unit
	}
	return fmt.Sprintf("every %d %ss", every, unit)
}

// addMonths returns the day of anchor, months later. A month too short
// for the day gives its last day: 31 January and one month is 28 or 29
// February.
func addMonths(anchor time.Time, months int) time.Time {
	first := time.Date(anchor.Year(), anchor.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(anchor.Day(), last)-1)
}

// slot returns the date of the occurrence with the given index. It
// always counts from the start, so the day of the month does not move
// after a short month.
func (sr Series) slot(index int) string {
	anchor, n := day(sr.Start), index*sr.Every
	switch sr.Unit {
	case Day:
		anchor = anchor.AddDate(0, 0, n)
	case Week:
		anchor = anchor.AddDate(0, 0, 7*n)
	case Year:
		anchor = addMonths(anchor, 12*n)
	default:
		anchor = addMonths(anchor, n)
	}
	return anchor.Format(isoDate)
}

// after returns the index of the first slot later than bound and not
// before today, or of the first one that is too late.
func (sr Series) after(bound, today string) int {
	index := 0
	for slot := sr.slot(0); !tooLate(slot) && (slot <= bound || slot < today); slot = sr.slot(index) {
		index++
	}
	return index
}

// Range returns the first and last days of the Day, the Monday-to-Sunday
// Week or the calendar Month that has the YYYY-MM-DD date.
func Range(unit, date string) (from, to string) {
	first, last := day(date), day(date)
	switch unit {
	case Week:
		first = first.AddDate(0, 0, -(int(first.Weekday())+6)%7)
		last = first.AddDate(0, 0, 6)
	case Month:
		first = first.AddDate(0, 0, 1-first.Day())
		last = first.AddDate(0, 1, -1)
	}
	return first.Format(isoDate), last.Format(isoDate)
}

// NormalizeTags returns the tags in lower case, without '#' and without
// empty or repeated ones, in alphabetical order. Commas and spaces
// divide tags, so "a,b work" is three of them.
func NormalizeTags(tags []string) []string {
	var clean []string
	for _, tag := range strings.FieldsFunc(strings.Join(tags, " "), func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if tag = strings.ToLower(strings.ReplaceAll(tag, "#", "")); tag != "" {
			clean = append(clean, tag)
		}
	}
	slices.Sort(clean)
	return slices.Compact(clean)
}
