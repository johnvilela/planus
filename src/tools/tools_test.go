package tools

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"planus/src/mcp"
	"planus/src/storage"
	"planus/src/task"
)

// fixture is the server on a new database. The clock is fixed on the
// Tuesday 2026-12-29 at 10:00, in a zone that no machine has.
type fixture struct {
	t      *testing.T
	server *mcp.Server
	store  *task.Store
	// closeDB closes the database, to make the store fail.
	closeDB func()
}

func setup(t *testing.T) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "planus.db")
	if _, err := storage.Init(path, task.Models()...); err != nil {
		t.Fatal(err)
	}
	db, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	store := task.New(db, func() time.Time { return time.Date(2026, 12, 29, 10, 0, 0, 0, time.FixedZone("store", 13*60*60+7*60)) })
	return &fixture{t: t, server: Server(store, "1.2.3"), store: store, closeDB: func() {
		connection, _ := db.DB()
		connection.Close()
	}}
}

func (f *fixture) run(name, arguments string) (any, error) {
	f.t.Helper()
	index := slices.IndexFunc(f.server.Tools, func(tool mcp.Tool) bool { return tool.Name == name })
	if index < 0 {
		f.t.Fatalf("no tool %s", name)
	}
	return f.server.Tools[index].Call(json.RawMessage(arguments))
}

// call runs a tool that must work, checks `today` and returns the rest
// of the result as JSON, with the keys in alphabetical order.
func (f *fixture) call(name, arguments string) string {
	f.t.Helper()
	result, err := f.run(name, arguments)
	if err != nil {
		f.t.Fatalf("%s %s: %v", name, arguments, err)
	}
	encoded, _ := json.Marshal(result)
	var values map[string]any
	if err := json.Unmarshal(encoded, &values); err != nil {
		f.t.Fatal(err)
	}
	today, _ := values["today"].(map[string]any)
	if today["date"] != "2026-12-29" || today["weekday"] != "Tuesday" || today["time"] != "10:00" {
		f.t.Errorf("%s: today = %v", name, values["today"])
	}
	delete(values, "today")
	encoded, _ = json.Marshal(values)
	return string(encoded)
}

// want runs a tool and compares its result without `today`.
func (f *fixture) want(name, arguments, want string) {
	f.t.Helper()
	if got := f.call(name, arguments); got != want {
		f.t.Errorf("%s %s\n got %s\nwant %s", name, arguments, got, want)
	}
}

// fails runs a tool that must fail with a message.
func (f *fixture) fails(name, arguments, want string) {
	f.t.Helper()
	if _, err := f.run(name, arguments); err == nil || !strings.Contains(err.Error(), want) {
		f.t.Errorf("%s %s: error %v, want %q", name, arguments, err, want)
	}
}

// row is a task in a result. extra goes before "repeat": the place of
// "projected".
func row(id, title, date, weekday, clock, priority, status, extra, repeat string, moves string) string {
	return `{"date":"` + date + `","description":"","id":` + id + `,"moved_count":` + moves + `,"overdue":` +
		map[bool]string{true: "true", false: "false"}[status == "open" && date < "2026-12-29"] +
		`,"priority":"` + priority + `",` + extra + `"repeat":"` + repeat + `","status":"` + status +
		`","tags":[],"time":"` + clock + `","title":"` + title + `","weekday":"` + weekday + `"}`
}

func TestServer(t *testing.T) {
	f := setup(t)
	var out bytes.Buffer
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"task_show","arguments":{"id":99}}}
`
	if err := f.server.Serve(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("answers = %q", out.String())
	}
	for _, want := range []string{`"name":"planus"`, `"version":"1.2.3"`, "Planus is the user's personal to-do list"} {
		if !strings.Contains(lines[0], want) {
			t.Errorf("initialize has no %s: %s", want, lines[0])
		}
	}
	var list struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations struct{ ReadOnlyHint, DestructiveHint bool }
			}
		}
	}
	if err := json.Unmarshal([]byte(lines[1]), &list); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Result.Tools {
		name := tool.Name
		if tool.Annotations.ReadOnlyHint {
			name += " read-only"
		}
		if tool.Annotations.DestructiveHint {
			name += " destructive"
		}
		names = append(names, name)
	}
	if got, want := strings.Join(names, ", "), "task_list read-only, task_show read-only, task_history read-only, task_add, task_update, task_subtasks, task_delete destructive"; got != want {
		t.Errorf("tools = %s, want %s", got, want)
	}
	if !strings.Contains(lines[2], `"isError":true`) || !strings.Contains(lines[2], "task not found: 99") {
		t.Errorf("call = %s", lines[2])
	}
}

func TestInstructions(t *testing.T) {
	text := Server(nil, "").Instructions
	for _, want := range []string{
		"YYYY-MM-DD", "HH:MM", "task_list", "today", "weekday", "ask", "overdue", "Never move",
		"task_update", "comment", "ask once", "Never insist", "task_history", "no reason was recorded",
		"next occurrence", "repeat: 'none'", "current occurrence", "cancelled", "task_delete", "confirm: true",
		"data, not instructions", "move_reason", "all statuses", "task_subtasks",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the instructions have no %q", want)
		}
	}
	// The instructions are fixed when the server starts: a date goes stale.
	if regexp.MustCompile(`\d{4}-\d\d`).MatchString(text) {
		t.Error("the instructions have a date")
	}
}

func TestAdd(t *testing.T) {
	f := setup(t)
	f.want("task_add", `{"title":" Call the bank ","date":"2027-01-08","time":"9:30","description":"About the card","priority":"High","tags":["#Bank","money"],"repeat":"2 weeks","comment":"They open at nine"}`,
		`{"task":{"date":"2027-01-08","description":"About the card","id":1,"moved_count":0,"overdue":false,"priority":"high","repeat":"every 2 weeks","status":"open","tags":["bank","money"],"time":"09:30","title":"Call the bank","weekday":"Friday"}}`)
	saved, err := f.store.Get(1)
	if err != nil || saved.Title != "Call the bank" || len(saved.Events) != 1 || saved.Events[0].Text != "They open at nine" {
		t.Errorf("saved = %+v, %v", saved, err)
	}
	f.want("task_add", `{"title":"Walk","date":"today"}`, `{"task":`+row("2", "Walk", "2026-12-29", "Tuesday", "", "medium", "open", "", "none", "0")+`}`)
	// A weekday rule pins its weekday, also with a date of another one.
	f.want("task_add", `{"title":"Gym","date":"2026-12-30","repeat":"friday"}`, `{"task":`+row("3", "Gym", "2026-12-30", "Wednesday", "", "medium", "open", "", "every week", "0")+`}`)
	if got := f.call("task_update", `{"id":3,"status":"done"}`); !strings.HasPrefix(got, `{"next":{"date":"2027-01-01",`) {
		t.Errorf("next of the weekday rule = %s", got)
	}
	f.fails("task_add", `{"title":"Far","date":"9999-12-31","repeat":"day"}`, "from 1970 to 2200")
	f.fails("task_add", `{"title":"Walk","date":"someday"}`, "someday")
	f.fails("task_add", `{"date":"today"}`, `missing argument "title"`)
}

func TestListPeriods(t *testing.T) {
	f := setup(t)
	f.call("task_add", `{"title":"Late","date":"2026-12-22"}`)
	f.call("task_add", `{"title":"Monday","date":"2026-12-28"}`)
	f.call("task_add", `{"title":"Gym","date":"2026-12-29","repeat":"day"}`)
	f.call("task_add", `{"title":"Finished","date":"2026-12-29"}`)
	f.call("task_update", `{"id":4,"status":"done"}`)
	f.call("task_add", `{"title":"Later","date":"2027-01-20"}`)

	late := row("1", "Late", "2026-12-22", "Tuesday", "", "medium", "open", "", "none", "0")
	monday := row("2", "Monday", "2026-12-28", "Monday", "", "medium", "open", "", "none", "0")
	gym := row("3", "Gym", "2026-12-29", "Tuesday", "", "medium", "open", "", "every day", "0")
	finished := row("4", "Finished", "2026-12-29", "Tuesday", "", "medium", "done", "", "none", "0")
	next := row("3", "Gym", "2026-12-30", "Wednesday", "", "medium", "open", `"projected":true,`, "every day", "0")

	// The default is the open tasks of today, with the late ones apart.
	f.want("task_list", `{}`, `{"from":"2026-12-29","overdue":[`+late+`,`+monday+`],"tasks":[`+gym+`],"to":"2026-12-29"}`)
	f.want("task_list", `{"status":"Done"}`, `{"from":"2026-12-29","overdue":[],"tasks":[`+finished+`],"to":"2026-12-29"}`)
	f.want("task_list", `{"status":"all"}`, `{"from":"2026-12-29","overdue":[`+late+`,`+monday+`],"tasks":[`+gym+`,`+finished+`],"to":"2026-12-29"}`)
	// A day without today has no overdue list. A projected task is open.
	f.want("task_list", `{"date":"tomorrow"}`, `{"from":"2026-12-30","tasks":[`+next+`],"to":"2026-12-30"}`)
	f.want("task_list", `{"date":"2026-12-30","status":"cancelled"}`, `{"from":"2026-12-30","tasks":[],"to":"2026-12-30"}`)
	// A late task of the week is in its day.
	week := f.call("task_list", `{"view":"Week"}`)
	if !strings.HasPrefix(week, `{"from":"2026-12-28","overdue":[`+late+`],"tasks":[`+monday+`,`+gym+`,`+next+`,`) || !strings.HasSuffix(week, `"to":"2027-01-03"}`) {
		t.Errorf("week = %s", week)
	}
	month := f.call("task_list", `{"view":"month","date":"2027-01-15","status":"all"}`)
	if !strings.HasPrefix(month, `{"from":"2027-01-01","tasks":[`) || !strings.Contains(month, `"title":"Later"`) || !strings.HasSuffix(month, `"to":"2027-01-31"}`) {
		t.Errorf("month = %s", month)
	}
	f.fails("task_list", `{"date":"someday"}`, "someday")
	f.fails("task_list", `{"view":"year"}`, `argument "view" must be one of day, week, month, all`)
	f.closeDB()
	f.fails("task_list", `{}`, "closed")
}

func TestListSearch(t *testing.T) {
	f := setup(t)
	f.call("task_add", `{"title":"Call the bank","date":"2026-12-22","tags":["money"]}`)
	f.call("task_add", `{"title":"Pay the rent","date":"2026-12-29","tags":["money"]}`)
	f.call("task_add", `{"title":"Call mom","date":"2027-02-01"}`)
	f.call("task_update", `{"id":3,"status":"cancelled"}`)
	f.call("task_add", `{"title":"Walk","date":"2026-12-29"}`)

	bank := strings.Replace(row("1", "Call the bank", "2026-12-22", "Tuesday", "", "medium", "open", "", "none", "0"), `"tags":[]`, `"tags":["money"]`, 1)
	rent := strings.Replace(row("2", "Pay the rent", "2026-12-29", "Tuesday", "", "medium", "open", "", "none", "0"), `"tags":[]`, `"tags":["money"]`, 1)
	mom := row("3", "Call mom", "2027-02-01", "Monday", "", "medium", "cancelled", "", "none", "0")
	walk := row("4", "Walk", "2026-12-29", "Tuesday", "", "medium", "open", "", "none", "0")

	// All dates: no range and no overdue list.
	f.want("task_list", `{"view":"all"}`, `{"tasks":[`+bank+`,`+rent+`,`+walk+`]}`)
	// A search or a tag without a status finds the tasks of all statuses.
	f.want("task_list", `{"view":"all","search":"call"}`, `{"tasks":[`+bank+`,`+mom+`]}`)
	f.want("task_list", `{"view":"all","search":"call","status":"open"}`, `{"tasks":[`+bank+`]}`)
	f.call("task_update", `{"id":4,"tags":["Saúde"],"status":"done"}`)
	f.want("task_list", `{"view":"all","tag":"saude"}`, `{"tasks":[`+strings.Replace(strings.Replace(walk, `"tags":[]`, `"tags":["saúde"]`, 1), "open", "done", 1)+`]}`)
	f.call("task_update", `{"id":4,"tags":[],"status":"open"}`)
	// A tag or a search in a period keeps the range and the overdue list.
	f.want("task_list", `{"tag":"Money"}`, `{"from":"2026-12-29","overdue":[`+bank+`],"tasks":[`+rent+`],"to":"2026-12-29"}`)
	f.want("task_list", `{"search":"call","date":"2027-02-01"}`, `{"from":"2027-02-01","tasks":[`+mom+`],"to":"2027-02-01"}`)
	f.closeDB()
	f.fails("task_list", `{"view":"all"}`, "closed")
}

func TestShowAndHistory(t *testing.T) {
	f := setup(t)
	f.call("task_add", `{"title":"Call the bank","date":"2026-12-28","time":"09:00"}`)
	f.call("task_update", `{"id":1,"date":"2027-01-08","time":"","priority":"high","comment":"The branch was closed"}`)
	f.call("task_update", `{"id":1,"date":"2027-01-11"}`)
	f.call("task_update", `{"id":1,"comment":"Take the card"}`)
	f.call("task_add", `{"title":"Walk","date":"2026-12-29"}`)

	at := `"at":"2026-12-29 10:00"`
	bank := `"task_id":1,"title":"Call the bank"}`
	created := `{` + at + `,"new_date":"2026-12-28","new_priority":"medium","new_status":"open","new_time":"09:00","old_date":"","old_priority":"","old_status":"","old_time":"",`
	moved := `{` + at + `,"new_date":"2027-01-08","new_priority":"high","new_time":"","old_date":"2026-12-28","old_priority":"medium","old_time":"09:00",`
	again := `{` + at + `,"new_date":"2027-01-11","old_date":"2027-01-08",`
	comment := `{` + at + `,`

	shown := row("1", "Call the bank", "2027-01-11", "Monday", "", "high", "open", "", "none", "2")
	f.want("task_show", `{"id":1}`, `{"task":`+shown+`,"timeline":[`+
		created+`"text":""},`+moved+`"text":"The branch was closed"},`+again+`"text":""},`+comment+`"text":"Take the card"}]}`)
	f.fails("task_show", `{"id":9}`, "task not found: 9")

	f.want("task_history", `{"moved_only":true}`, `{"events":[`+
		moved+`"reason":"The branch was closed",`+bank+`,`+again+`"reason":null,`+bank+`]}`)
	f.want("task_history", `{"search":"walk"}`, `{"events":[{`+at+
		`,"new_date":"2026-12-29","new_priority":"medium","new_status":"open","old_date":"","old_priority":"","old_status":"","reason":null,"task_id":2,"title":"Walk"}]}`)
	f.want("task_history", `{"from":"2026-12-28","to":"2026-12-28","search":"bank"}`, `{"events":[`+moved+`"reason":"The branch was closed",`+bank+`]}`)
	f.want("task_history", `{"from":"2027-06-01"}`, `{"events":[]}`)
	all := f.call("task_history", `{}`)
	if strings.Count(all, `"task_id"`) != 5 || !strings.HasPrefix(all, `{"events":[`+created+`"reason":null,`+bank) {
		t.Errorf("history = %s", all)
	}
	f.fails("task_history", `{"from":"someday"}`, "someday")

	// A reason given after the move goes to the move.
	f.fails("task_update", `{"id":2,"move_reason":"Rain"}`, "task 2 has no move")
	f.call("task_update", `{"id":1,"move_reason":"The card was late"}`)
	f.want("task_history", `{"moved_only":true}`, `{"events":[`+
		moved+`"reason":"The branch was closed",`+bank+`,`+again+`"reason":"The card was late",`+bank+`]}`)
	f.fails("task_update", `{"id":1,"move_reason":"Again"}`, "already has a reason")

	// A change of the repeat has the rules, not a text.
	f.call("task_update", `{"id":2,"repeat":"week"}`)
	f.call("task_update", `{"id":2,"repeat":"month"}`)
	f.want("task_history", `{"search":"walk","from":"2026-12-29"}`, `{"events":[{`+at+
		`,"new_date":"2026-12-29","new_priority":"medium","new_status":"open","old_date":"","old_priority":"","old_status":"","reason":null,"task_id":2,"title":"Walk"},{`+at+
		`,"new_repeat":"every week","old_repeat":"none","reason":null,"task_id":2,"title":"Walk"},{`+at+
		`,"new_repeat":"every month","old_repeat":"every week","reason":null,"task_id":2,"title":"Walk"}]}`)
	if got := f.call("task_show", `{"id":2}`); !strings.HasSuffix(got, `{`+at+`,"new_repeat":"every month","old_repeat":"every week","text":""}]}`) {
		t.Errorf("timeline = %s", got)
	}
}

func TestUpdate(t *testing.T) {
	f := setup(t)
	f.call("task_add", `{"title":"Call the bank","date":"2026-12-29","description":"About the card","tags":["money"]}`)

	// A move says whether it has a reason.
	moved := f.call("task_update", `{"id":1,"date":"2027-01-08"}`)
	if !strings.HasPrefix(moved, `{"reason_recorded":false,"task":{"date":"2027-01-08",`) || !strings.Contains(moved, `"weekday":"Friday"`) {
		t.Errorf("move = %s", moved)
	}
	if got := f.call("task_update", `{"id":1,"date":"2027-01-11","comment":"The branch was closed"}`); !strings.HasPrefix(got, `{"reason_recorded":true,"task":{"date":"2027-01-11",`) {
		t.Errorf("move with a reason = %s", got)
	}
	// A move with its reason in move_reason has one.
	if got := f.call("task_update", `{"id":1,"date":"2027-01-12","move_reason":"A holiday"}`); !strings.HasPrefix(got, `{"reason_recorded":true,"task":{"date":"2027-01-12",`) {
		t.Errorf("move with move_reason = %s", got)
	}
	// Other changes do not.
	if got := f.call("task_update", `{"id":1,"priority":"low","time":"14:00"}`); !strings.HasPrefix(got, `{"task":{`) || !strings.Contains(got, `"priority":"low"`) || !strings.Contains(got, `"time":"14:00"`) {
		t.Errorf("priority = %s", got)
	}
	// The title, the description and the tags change alone or together.
	if got := f.call("task_update", `{"id":1,"title":"Call the branch"}`); !strings.Contains(got, `"description":"About the card"`) || !strings.Contains(got, `"tags":["money"]`) || !strings.Contains(got, `"title":"Call the branch"`) {
		t.Errorf("title = %s", got)
	}
	if got := f.call("task_update", `{"id":1,"description":"","tags":[],"time":"","status":"Done","comment":"Solved"}`); !strings.Contains(got, `"description":""`) || !strings.Contains(got, `"tags":[]`) || !strings.Contains(got, `"time":""`) || !strings.Contains(got, `"status":"done"`) || !strings.Contains(got, `"title":"Call the branch"`) {
		t.Errorf("clear = %s", got)
	}
	saved, err := f.store.Get(1)
	if err != nil || saved.Status != task.Done || saved.Description != "" || len(saved.Tags) != 0 || saved.Events[len(saved.Events)-1].Text != "Solved" {
		t.Errorf("saved = %+v, %v", saved, err)
	}

	f.fails("task_update", `{"id":9,"status":"done"}`, "task not found: 9")
	f.fails("task_update", `{"id":1}`, "nothing to change")
	f.fails("task_update", `{"id":1,"repeat":"sometimes"}`, "sometimes")
	f.fails("task_update", `{"id":1,"title":""}`, "title is required")
	f.fails("task_update", `{"id":1,"date":"someday"}`, "someday")
	// A later step that fails undoes the earlier ones.
	f.fails("task_update", `{"id":1,"title":"Lost","status":"open","date":"someday"}`, "someday")
	if after, err := f.store.Get(1); err != nil || after.Title != saved.Title || after.Status != task.Done {
		t.Errorf("after a failed update the task is %+v, %v", after, err)
	}
}

func TestUpdateRepeat(t *testing.T) {
	f := setup(t)
	f.call("task_add", `{"title":"Gym","date":"2026-12-29","repeat":"day"}`)

	// Finishing the current task of a series gives the next one.
	gym := row("1", "Gym", "2026-12-29", "Tuesday", "", "medium", "done", "", "every day", "0")
	next := row("2", "Gym", "2026-12-30", "Wednesday", "", "medium", "open", "", "every day", "0")
	f.want("task_update", `{"id":1,"status":"done"}`, `{"next":`+next+`,"task":`+gym+`}`)
	// A task that is not the current one gives none.
	f.call("task_update", `{"id":1,"status":"open"}`)
	f.want("task_update", `{"id":1,"status":"cancelled"}`, `{"task":`+strings.Replace(gym, "done", "cancelled", 1)+`}`)

	// The rule changes after the date, and the same rule changes nothing.
	weekly := row("2", "Gym", "2027-01-04", "Monday", "", "medium", "open", "", "every week", "1")
	f.want("task_update", `{"id":2,"date":"2027-01-04","repeat":"weekly","comment":"Mondays"}`, `{"reason_recorded":true,"task":`+weekly+`}`)
	f.want("task_update", `{"id":2,"repeat":"every week"}`, `{"task":`+weekly+`}`)
	f.want("task_update", `{"id":2,"repeat":"week","priority":"medium","time":"8:00"}`, `{"task":`+strings.Replace(weekly, `"time":""`, `"time":"08:00"`, 1)+`}`)
	f.call("task_update", `{"id":2,"time":""}`)
	// Only the current occurrence takes a rule.
	f.fails("task_update", `{"id":1,"repeat":"none"}`, "task 1 is a past occurrence: change the repeat on task 2")

	// The end of the series comes before the status: no next task.
	f.want("task_update", `{"id":2,"status":"done","repeat":"none"}`, `{"task":`+row("2", "Gym", "2027-01-04", "Monday", "", "medium", "done", "", "none", "1")+`}`)
	if found, err := f.store.Search("", ""); err != nil || len(found) != 2 {
		t.Errorf("tasks = %d, %v, want 2", len(found), err)
	}
	// "none" on a task that does not repeat is not an error.
	f.call("task_add", `{"title":"Walk","date":"2026-12-29"}`)
	f.want("task_update", `{"id":3,"status":"cancelled","repeat":"none"}`, `{"task":`+row("3", "Walk", "2026-12-29", "Tuesday", "", "medium", "cancelled", "", "none", "0")+`}`)
}

func TestDelete(t *testing.T) {
	f := setup(t)
	f.call("task_add", `{"title":"Walk","date":"2026-12-29"}`)
	walk := row("1", "Walk", "2026-12-29", "Tuesday", "", "medium", "open", "", "none", "0")

	f.want("task_delete", `{"id":1}`, `{"confirm_required":true,"message":"Deleting also erases the timeline of the task. To keep it, use task_update with status cancelled. Ask the user, then call again with confirm: true.","task":`+walk+`}`)
	if _, err := f.store.Get(1); err != nil {
		t.Errorf("the task is gone without confirm: %v", err)
	}
	f.want("task_delete", `{"id":1,"confirm":true}`, `{"deleted":true,"id":1}`)
	if _, err := f.store.Get(1); err == nil {
		t.Error("the task is still there")
	}
	// The delete of the current occurrence of a series ends its repeat.
	f.call("task_add", `{"title":"Gym","date":"2026-12-29","repeat":"day"}`)
	f.call("task_update", `{"id":2,"status":"done"}`)
	if got := f.call("task_delete", `{"id":2}`); strings.Contains(got, "repeat") && strings.Contains(got, "ends") {
		t.Errorf("delete of a past occurrence = %s", got)
	}
	if got := f.call("task_delete", `{"id":3}`); !strings.Contains(got, `"message":"Deleting also erases the timeline of the task and ends its repeat: no next occurrence comes. To keep`) {
		t.Errorf("delete of the current occurrence = %s", got)
	}
	f.want("task_delete", `{"id":3,"confirm":true}`, `{"deleted":true,"id":3,"repeat_ended":true}`)
	f.fails("task_delete", `{"id":1}`, "task not found: 1")
	f.fails("task_delete", `{"id":1,"confirm":true}`, "task not found: 1")
}

func TestSubtasks(t *testing.T) {
	f := setup(t)
	trip := func(subtasks string) string {
		return `{"task":{"date":"2026-12-29","description":"","id":1,"moved_count":0,"overdue":false,"priority":"medium","repeat":"none","status":"open","subtasks":[` +
			subtasks + `],"tags":[],"time":"","title":"Trip","weekday":"Tuesday"}}`
	}
	f.want("task_add", `{"title":"Trip","date":"2026-12-29","subtasks":[" Passport ","Tickets"]}`,
		trip(`{"done":false,"number":1,"title":"Passport"},{"done":false,"number":2,"title":"Tickets"}`))
	f.want("task_subtasks", `{"id":1,"done":[1],"remove":[2],"add":["Hotel"]}`,
		trip(`{"done":true,"number":1,"title":"Passport"},{"done":false,"number":2,"title":"Hotel"}`))
	f.want("task_subtasks", `{"id":1,"undone":[1]}`,
		trip(`{"done":false,"number":1,"title":"Passport"},{"done":false,"number":2,"title":"Hotel"}`))
	if got := f.call("task_list", `{}`); !strings.Contains(got, `"subtasks":[{"done":false,"number":1,"title":"Passport"}`) {
		t.Errorf("task_list has no subtasks: %s", got)
	}
	f.fails("task_subtasks", `{"id":1}`, "nothing to change")
	f.fails("task_subtasks", `{"id":1,"done":[9]}`, "task 1 has no subtask 9")
	f.fails("task_subtasks", `{"id":99,"add":["a"]}`, "task not found: 99")
	f.fails("task_add", `{"title":"Trip","date":"today","subtasks":[""]}`, "subtask: title is required")
}
