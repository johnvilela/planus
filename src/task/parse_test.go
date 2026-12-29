package task

import (
	"slices"
	"strings"
	"testing"
)

// today is a Tuesday.
const today = "2026-12-29"

func TestParseDate(t *testing.T) {
	for text, want := range map[string]string{
		"today":        "2026-12-29",
		" Tomorrow ":   "2026-12-30",
		"YESTERDAY":    "2026-12-28",
		"2027-02-03":   "2027-02-03",
		"03/02/2027":   "2027-02-03",
		"3/2/2027":     "2027-02-03",
		"29/02/2028":   "2028-02-29",
		"wednesday":    "2026-12-30",
		"Fri":          "2027-01-01",
		"monday":       "2027-01-04",
		"tuesday":      "2027-01-05", // strictly after today
		"tue":          "2027-01-05",
		"next friday":  "2027-01-01",
		"Next Tue":     "2027-01-05",
		"sunday":       "2027-01-03",
		"sat":          "2027-01-02",
		"thu":          "2026-12-31",
		"next tuesday": "2027-01-05",
		"1970-01-01":   "1970-01-01",
		"31/12/2200":   "2200-12-31",
	} {
		if got, err := ParseDate(text, today); err != nil || got != want {
			t.Errorf("ParseDate(%q) = %q, %v; want %q", text, got, err, want)
		}
	}
	for _, text := range []string{"", "31/02/2027", "2027-02-31", "2027-2-3", "someday", "next", "next week", "fr", "02/03", "tues", "1969-12-31", "2201-01-01", "9999-12-31", "01/01/2201", "0001-01-01"} {
		if got, err := ParseDate(text, today); err == nil {
			t.Errorf("ParseDate(%q) = %q, want an error", text, got)
		}
	}
}

func TestParseTime(t *testing.T) {
	for text, want := range map[string]string{"": "", " ": "", "9:30": "09:30", "09:30": "09:30", "23:59": "23:59", " 0:05 ": "00:05"} {
		if got, err := ParseTime(text); err != nil || got != want {
			t.Errorf("ParseTime(%q) = %q, %v; want %q", text, got, err, want)
		}
	}
	for _, text := range []string{"24:00", "9", "9:60", "nine", "9:30pm", "09:30:00"} {
		if got, err := ParseTime(text); err == nil {
			t.Errorf("ParseTime(%q) = %q, want an error", text, got)
		}
	}
}

func TestParsePriority(t *testing.T) {
	for text, want := range map[string]string{"": Medium, "high": High, " HIGH ": High, "Medium": Medium, "low": Low} {
		if got, err := ParsePriority(text); err != nil || got != want {
			t.Errorf("ParsePriority(%q) = %q, %v; want %q", text, got, err, want)
		}
	}
	if got, err := ParsePriority("urgent"); err == nil {
		t.Errorf("ParsePriority(urgent) = %q, want an error", got)
	}
}

func TestParseEvery(t *testing.T) {
	type rule struct {
		every int
		unit  string
	}
	for text, want := range map[string]rule{
		"":              {},
		"none":          {},
		"day":           {1, Day},
		"week":          {1, Week},
		"Month":         {1, Month},
		"year":          {1, Year},
		"2 weeks":       {2, Week},
		"every 2 weeks": {2, Week},
		"every week":    {1, Week},
		"15 days":       {15, Day},
		"3 month":       {3, Month},
		"daily":         {1, Day},
		"weekly":        {1, Week},
		"monthly":       {1, Month},
		"yearly":        {1, Year},
		"monday":        {1, Week},
		" Friday ":      {1, Week},
		"every friday":  {1, Week},
		"sun":           {1, Week},
		"1000 days":     {1000, Day},
	} {
		every, unit, err := ParseEvery(text)
		if err != nil || every != want.every || unit != want.unit {
			t.Errorf("ParseEvery(%q) = %d, %q, %v; want %d, %q", text, every, unit, err, want.every, want.unit)
		}
	}
	for _, text := range []string{"0 days", "1001 days", "99999999999999999999 days", "fortnight", "2", "every", "-1 week"} {
		if every, unit, err := ParseEvery(text); err == nil {
			t.Errorf("ParseEvery(%q) = %d, %q; want an error", text, every, unit)
		}
	}
}

func TestDescribe(t *testing.T) {
	for want, rule := range map[string]Series{
		"none":          {},
		"every day":     {Every: 1, Unit: Day},
		"every 2 weeks": {Every: 2, Unit: Week},
	} {
		if got := Describe(rule.Every, rule.Unit); got != want {
			t.Errorf("Describe(%d, %q) = %q, want %q", rule.Every, rule.Unit, got, want)
		}
		// What Describe writes, ParseEvery reads.
		if every, unit, err := ParseEvery(want); err != nil || every != rule.Every || unit != rule.Unit {
			t.Errorf("ParseEvery(%q) = %d, %q, %v", want, every, unit, err)
		}
	}
}

func TestSlots(t *testing.T) {
	for name, test := range map[string]struct {
		series Series
		want   string
	}{
		"daily":                    {Series{Start: "2026-12-30", Every: 1, Unit: Day}, "2026-12-30 2026-12-31 2027-01-01 2027-01-02"},
		"every 3 days":             {Series{Start: "2026-12-30", Every: 3, Unit: Day}, "2026-12-30 2027-01-02 2027-01-05 2027-01-08"},
		"weekly across the year":   {Series{Start: "2026-12-28", Every: 1, Unit: Week}, "2026-12-28 2027-01-04 2027-01-11 2027-01-18"},
		"every 2 weeks":            {Series{Start: "2026-12-28", Every: 2, Unit: Week}, "2026-12-28 2027-01-11 2027-01-25 2027-02-08"},
		"monthly on the 31st":      {Series{Start: "2027-01-31", Every: 1, Unit: Month}, "2027-01-31 2027-02-28 2027-03-31 2027-04-30"},
		"monthly in a leap year":   {Series{Start: "2028-01-31", Every: 1, Unit: Month}, "2028-01-31 2028-02-29 2028-03-31 2028-04-30"},
		"every 2 months":           {Series{Start: "2026-12-31", Every: 2, Unit: Month}, "2026-12-31 2027-02-28 2027-04-30 2027-06-30"},
		"yearly on the leap day":   {Series{Start: "2028-02-29", Every: 1, Unit: Year}, "2028-02-29 2029-02-28 2030-02-28 2031-02-28"},
		"every 4 years, leap days": {Series{Start: "2028-02-29", Every: 4, Unit: Year}, "2028-02-29 2032-02-29 2036-02-29 2040-02-29"},
	} {
		var got []string
		for k := range 4 {
			got = append(got, test.series.slot(k))
		}
		if strings.Join(got, " ") != test.want {
			t.Errorf("%s: slots = %v, want %s", name, got, test.want)
		}
	}
}

func TestSlotAfter(t *testing.T) {
	weekly := Series{Start: "2026-12-28", Every: 1, Unit: Week}
	for _, test := range []struct{ bound, today, want string }{
		{"2026-12-28", "2026-12-28", "2027-01-04"},
		{"2027-01-01", "2027-01-01", "2027-01-04"},
		{"2027-01-04", "2026-12-29", "2027-01-11"}, // the bound is a slot: later than it
		{"2026-12-28", "2027-01-11", "2027-01-11"}, // not before today, and today is a slot
		{"2026-12-28", "2027-01-12", "2027-01-18"},
	} {
		if got := weekly.slot(weekly.after(test.bound, test.today)); got != test.want {
			t.Errorf("after(%s, %s) = %s, want %s", test.bound, test.today, got, test.want)
		}
	}
}

func TestRange(t *testing.T) {
	for _, test := range []struct{ unit, date, from, to string }{
		{Day, "2026-12-29", "2026-12-29", "2026-12-29"},
		{Week, "2026-12-29", "2026-12-28", "2027-01-03"}, // crosses the year
		{Week, "2026-12-28", "2026-12-28", "2027-01-03"}, // a Monday
		{Week, "2027-01-03", "2026-12-28", "2027-01-03"}, // a Sunday
		{Month, "2026-12-29", "2026-12-01", "2026-12-31"},
		{Month, "2028-02-10", "2028-02-01", "2028-02-29"},
		{Month, "2027-02-28", "2027-02-01", "2027-02-28"},
	} {
		if from, to := Range(test.unit, test.date); from != test.from || to != test.to {
			t.Errorf("Range(%s, %s) = %s, %s; want %s, %s", test.unit, test.date, from, to, test.from, test.to)
		}
	}
}

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{" #Work ", "home", "WORK", "#", "", "#home", "água", "two words", "a,b Work", " , "})
	want := []string{"a", "b", "home", "two", "words", "work", "água"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeTags = %q, want %q", got, want)
	}
	if got := NormalizeTags(nil); len(got) != 0 {
		t.Fatalf("NormalizeTags(nil) = %q, want none", got)
	}
}

func TestFormat(t *testing.T) {
	if got := Format("2027-01-01", "Mon 02/01/2006"); got != "Fri 01/01/2027" {
		t.Fatalf("Format = %q, want Fri 01/01/2027", got)
	}
	if got := Format(today, "Monday"); got != "Tuesday" {
		t.Fatalf("Format = %q, want Tuesday", got)
	}
}

// A date after the last one Planus takes ends every count of slots, also
// one with a year of five digits, which sorts before the others.
func TestSlotsEnd(t *testing.T) {
	if got := (Series{Start: "2200-12-30", Every: 1, Unit: Day}).after("2200-12-31", "2300-01-01"); got != 2 {
		t.Fatalf("after the last date = %d, want 2", got)
	}
	if got := (Series{Start: "9999-12-31", Every: 1, Unit: Day}).after("9999-12-31", today); got != 0 {
		t.Fatalf("after a start that is too late = %d, want 0", got)
	}
}
