# Planus

Planus is a personal to-do manager for the terminal: the tasks of the day, the week and the month, tasks that repeat, and a timeline for each task that records every comment and every move with its reason. It has a CLI, a dashboard and an MCP server for AI agents, over one SQLite file. A task that you do not finish keeps its date and shows as overdue: nothing moves by itself.

## Install

On Linux (x86-64), this command downloads the binary of the newest release, checks its checksum, creates the database and puts `planus` in `~/.local/bin`:

```sh
curl -fsSL https://raw.githubusercontent.com/johnvilela/planus/master/install.sh | sh
```

| Variable | Meaning | Default |
| --- | --- | --- |
| `PLANUS_VERSION` | Release to install, a tag such as `v<major>.<minor>.<patch>` | The newest |
| `PLANUS_INSTALL_DIR` | Folder of the binary | `~/.local/bin` |
| `PLANUS_DB` | Database file | `~/.planus/planus.db` |

Then do the first steps:

```sh
planus version                     # the install worked
planus add Call the bank --time 9:30
planus                             # the dashboard of today
planus setup claude                # optional: connect an AI agent (or codex, opencode, gemini, antigravity)
```

The script tells you when the folder is not in your `PATH`. For another system, build from source: see [Development](#development). To uninstall, delete `~/.local/bin/planus`. Your data is in `~/.planus`.

### Update

```sh
planus version          # the version you have
planus update --check   # tell if a newer version exists
planus update           # install it
planus update --refresh # do only the steps after an install
```

`planus update` asks GitHub for the newest release. When it is newer, Planus runs the install script of that release for the folder of your binary. The script makes a copy of your database beside it, as `planus.db.backup-<date>-<time>`, and the new version applies its migrations. When that fails, the script puts the database back and your version stays. Then the new version writes the skills again for each agent that has them. Delete the copy when the new version works for you.

`planus update --refresh` does the last steps without a new version, for example after you build from source: it applies the migrations to an older database, with a copy first, and writes the skills again.

### Release a version

A version is a Git tag of the form `v<major>.<minor>.<patch>`. When the tag goes to GitHub, `.github/workflows/release.yml` runs `go vet` and `make cover`, builds the binary with that version and makes a release with `planus-linux-amd64` and `checksums.txt`:

```sh
git tag <tag>
git push origin <tag>
```

## Usage

`planus help` shows all commands. The examples ran on Tuesday 29/12/2026.

```console
$ planus add Call the bank --time 9:30 --priority high --tags "bank money"
Task 1 created: Tue 29/12/2026 09:30, high
$ planus add Send the report --date yesterday --desc "Numbers of the quarter" --tags work
Task 2 created: Mon 28/12/2026, medium
$ planus add Pay the rent --date 05/01/2027 --every month
Task 3 created: Tue 05/01/2027, medium, every month
$ planus add Gym --every monday
Task 4 created: Mon 04/01/2027, medium, every week
```

The title is all the words that are not flags, so it needs no quotes. The value of a flag is one word: quote it when it has a space (`--every "2 weeks"`). Write `--` before a text with a word that starts with a dash: `planus comment 12 -- -5 units arrived`.

| Value | Accepted |
| --- | --- |
| `--date` | `today`, `tomorrow`, `yesterday`, a weekday (`friday`, `fri`, `"next friday"`: the first one after today), `2027-01-31`, `31/01/2027`, with a year from 1970 to 2200. Default: today |
| `--time` | `9:30`, `14:00`. `none` removes it |
| `--priority` | `high`, `medium` (default), `low` |
| `--tags` | Words in one value, divided by spaces or commas: `"bank money"`. `""` removes them |
| `--every` | `day`, `week`, `"2 weeks"`, `month`, `year`, `weekly`, or a weekday: every week on that day. Without `--date` the task starts on the first such day, today included; with `--date` it keeps its date and the next ones are on the weekday. `none` ends the repeat |

A comment goes to the timeline of the task. With `--date`, `--time` or `--priority` it also moves the task, and the text is the reason:

```console
$ planus comment 1 The branch was closed --date friday --priority medium
Task 1: comment added, date Tue 29/12/2026 -> Fri 01/01/2027, priority high -> medium
$ planus 1
#1 Call the bank
Status       open
Date         Fri 01/01/2027 09:30
Priority     medium
Tags         #bank #money
Repeat       none

Timeline
  29/12/2026 16:33  Created
  29/12/2026 16:33  The branch was closed
                    date Tue 29/12/2026 -> Fri 01/01/2027
                    priority high -> medium
```

`planus <id>` and `planus show <id>` are the same. The text is optional: `planus comment 1 --date tomorrow` moves the task without a reason, and `planus comment 1 The bank was closed --reason` gives the reason of the last move afterwards. `edit` changes the texts, and accepts the same `--date`, `--time`, `--priority` and `--every`:

```console
$ planus edit 2 --title "Send the sales report" --tags "work sales"
Task 2: title Send the report -> Send the sales report, tags work -> sales work
$ planus edit 3 --every none
Task 3: repeat every month -> none
```

The repeat changes only on the current occurrence of a repeating task, while it is open: on an older occurrence, the error names the task to change. The same rule again changes nothing.

`done`, `cancel` and `reopen` change the status, with an optional text for the timeline. A cancelled task keeps its timeline. Finishing or cancelling a task that repeats creates its next occurrence:

```console
$ planus done 4
Task 4 done. Next: task 5 on Mon 11/01/2027.
$ planus cancel 2 no longer needed
Task 2 cancelled.
$ planus reopen 2
Task 2 reopened.
```

A task can have subtasks: a to-do list inside it, where each item is only a title that is done or not. They give the task a progress bar in the views. `planus sub <id> <title>` adds one, `--done`, `--undo` and `--remove` take the number of a subtask or several (`--done "1 3"`), and `planus sub <id>` shows the list:

```console
$ planus sub 1 Find the contract number
#1 Call the bank
Subtasks ░░░░░░░░░░░░░░░░░░░░ 0/1
   1 [ ] Find the contract number
$ planus sub 1 Write down the questions --done 1
#1 Call the bank
Subtasks ██████████░░░░░░░░░░ 1/2
   1 [x] Find the contract number
   2 [ ] Write down the questions
```

The timeline does not record subtasks, and the task stays open when all of them are done. The next occurrence of a task that repeats gets the same subtasks, not done.

`planus day`, `planus week` (Monday to Sunday) and `planus month` show the period that has a date, today by default: `planus week "next monday"`, `planus month 2027-01-10`. The marks are `[ ]` open, `[!]` overdue, `[x]` done, `[-]` cancelled and `[~]` a later occurrence of a task that repeats.

```console
$ planus day
Tue 29/12/2026

Overdue
    2 [!] Mon 28/12/2026       medium Send the sales report #sales #work
$ planus week
Mon 28/12/2026 - Sun 03/01/2027

Mon 28/12/2026
    2 [!]       medium Send the sales report #sales #work

Fri 01/01/2027
    1 [ ] 09:30 medium Call the bank ██░░░ 1/2 #bank #money
```

`search` looks for every word in the title, the description, the tags, the comments and the subtasks, in tasks of every date and status, without regard to case and accents; `--tag` keeps the tasks with one tag, also without regard to accents. `delete` also erases the timeline, so it needs `--yes`. The delete of the current occurrence of a repeating task also ends its repeat, and the command says so:

```console
$ planus search branch
    1 [ ] Fri 01/01/2027 09:30 medium Call the bank ██░░░ 1/2 #bank #money
$ planus search --tag work
    2 [!] Mon 28/12/2026       medium Send the sales report #sales #work
$ planus delete 2 --yes
Task 2 deleted.
```

## Dashboard

In a terminal, `planus` without a command opens the dashboard. When the output is not a terminal, it prints the day. `planus add`, `planus edit <id>` and `planus comment <id>` without more arguments open the form of the dashboard.

| Key | Action |
| --- | --- |
| `tab`, `1`, `2`, `3` | Next view; day, week, month |
| `←` `→` | Period before and after |
| `t` | Back to today |
| `↑` `↓` or `k` `j` | Move in the list |
| `enter` | Open the task with its subtasks and its timeline (`esc` goes back) |
| `s`, `tab`, `space`, `X` | In an open task: add subtasks (each `enter` adds one), go to the next subtask, check or uncheck it, remove it |
| `a`, `e`, `c` | Add a task, edit its texts, comment or move it |
| `d`, `x`, `r` | Done, cancel, reopen |
| `D` | Delete, after `y` |
| `/` | Search (`enter` searches, `esc` leaves the search) |
| `q`, `ctrl+c` | Quit |

In a form, `tab` and `↑` `↓` change the field, `enter` goes to the next field and saves on the last one, `ctrl+s` saves and `esc` cancels.

## AI agents

```sh
planus setup claude    # or codex, opencode, gemini, antigravity
```

`planus setup` needs the command of the agent in your `PATH`. It adds the MCP server `planus` (the command `planus mcp`, on stdin and stdout) to the agent with the agent's own `mcp add` command, and writes two skills to `~/.claude/skills` (Claude Code), `~/.agents/skills` (Codex, opencode and Gemini CLI) or `~/.gemini/config/skills` (Antigravity). For Antigravity the command is `agy`: it saves the server in `~/.gemini/config/mcp_config.json`, which the app, the CLI and the IDE of Antigravity share. Gemini CLI starts MCP servers only in a folder that you trust. The MCP server needs the database: when it does not exist yet, `planus setup` tells you to run `planus init`. Start a new session of the agent after it.

- `planus-plan`: "plan my day", "what is overdue", "reschedule what I did not finish". It shows the tasks and moves them only after you approve.
- `planus-review`: "review my week", "why did this slip", "what do I keep postponing". It reports only the reasons that were recorded.

| Tool | What it does |
| --- | --- |
| `task_list` | The tasks of a day, a week, a month or every date, with today and the overdue tasks; filters by status, tag and text. With a tag or a text it returns all statuses unless a status is given |
| `task_show` | One task with its timeline |
| `task_history` | The events of all tasks in a range of dates: comments, moves and their reasons |
| `task_add` | Creates a task |
| `task_update` | Comments, moves, finishes, cancels, reopens or edits a task, changes its repeat rule, or gives the reason of its last move afterwards (`move_reason`) |
| `task_subtasks` | Adds subtasks to a task, finishes them, opens them again or removes them, by their number |
| `task_delete` | Deletes a task and its timeline, only with `confirm: true`. It tells when the delete also ends a repeat |

## Database

The data is one SQLite file: the path in the `PLANUS_DB` environment variable, or `~/.planus/planus.db` without it. `planus init` creates it, or applies the migrations of a new version; the install script runs it for you. With a database of an older version, the other commands stop and tell you to run it. Before an update changes the database, a copy stays beside it.

## Development

You need Go 1.27.3 or newer (see `go.mod`) and a C compiler such as `gcc`: the SQLite driver uses cgo.

```sh
make dev     # bin/planus-dev: debug build, with its own database planus-dev.db in the project root
make prod    # bin/planus: the build of a release
make cover   # all tests; fails when one statement has no test
go vet ./...
```

To try a build without your real data, give it a database of its own:

```sh
PLANUS_DB=/tmp/planus-try.db ./bin/planus-dev init
PLANUS_DB=/tmp/planus-try.db ./bin/planus-dev
```

The rules are in `AGENTS.md`. All code is written with TDD: a failing test first, then the smallest code that makes it pass. Coverage is 100% of the statements, and `make cover` fails below that. A development build does not run `planus update`: get the new code and run `make dev` again.
