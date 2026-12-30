package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"planus/skills"
	"planus/src/setup"
	"planus/src/storage"
	"planus/src/task"
	"planus/src/update"
)

// devDatabase is the database of a development build. The Makefile sets it.
var devDatabase string

// databasePath returns the database file: PLANUS_DB, else the database
// of a development build, else ~/.planus/planus.db.
func databasePath() (string, error) {
	if devDatabase != "" && os.Getenv("PLANUS_DB") == "" {
		return devDatabase, nil
	}
	return storage.Path()
}

// open opens the database for a command. Only 'planus init' creates and
// migrates it: a database that lacks a table of this version is an error.
func open(std streams) (*task.Store, error) {
	path, err := databasePath()
	if err != nil {
		return nil, err
	}
	db, err := storage.Open(path)
	if errors.Is(err, storage.ErrNotInitialized) {
		return nil, fmt.Errorf("%w. Run 'planus init' to create it", err)
	}
	if err != nil {
		return nil, err
	}
	pending, err := storage.Pending(db, task.Models()...)
	if err == nil && len(pending) > 0 {
		err = fmt.Errorf("the database %s is from an older version. Run 'planus init' to update it", path)
	}
	return task.New(db, std.now), err
}

func initialize(std streams) error {
	path, err := databasePath()
	if err != nil {
		return err
	}
	created, err := storage.Init(path, task.Models()...)
	if err != nil {
		return err
	}
	state := "up to date"
	if created {
		state = "created"
	}
	return write(std, "✓ Database "+state+": "+path)
}

// connect sets Planus up for an AI agent.
func connect(std streams, words []string) error {
	if len(words) == 0 {
		return usageError("give an agent: claude, codex or opencode")
	}
	binary, errBinary := os.Executable()
	home, errHome := os.UserHomeDir()
	if err := errors.Join(errBinary, errHome); err != nil {
		return err
	}
	lines, err := setup.Setup(words[0], binary, home, skills.Files)
	if err != nil {
		return err
	}
	// The MCP server needs the database. With a home, its path has no error.
	path, _ := databasePath()
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		lines = append(lines, "The database does not exist yet: run 'planus init' to create it.")
	}
	return write(std, strings.Join(lines, "\n"))
}

func runUpdate(std streams, flags map[string]string) error {
	check, again := flags["check"] == "true", flags["refresh"] == "true"
	switch {
	case check && again:
		return usageError("give --check or --refresh, not the two")
	case again:
		return update.Refresh(std.stdout, func() error { return migrate(std) }, func() error { return refreshSkills(std) })
	case devDatabase != "":
		return errors.New("a development build does not update: get the new code and run 'make dev'")
	}
	// Without the path of the binary, Update fails before it installs.
	binary, _ := os.Executable()
	return update.Update(version, binary, check, std.stdout, std.stderr)
}

// migrate applies the migrations of this version to a database of an
// older one, with a copy of the database first, beside it. It does
// nothing without a database, or with one that is up to date.
func migrate(std streams) error {
	path, err := databasePath()
	if err != nil {
		return err
	}
	db, err := storage.Open(path)
	if errors.Is(err, storage.ErrNotInitialized) {
		return nil
	} else if err != nil {
		return err
	}
	pending, err := storage.Pending(db, task.Models()...)
	if err != nil || len(pending) == 0 {
		return err
	}
	backup := path + ".backup-" + std.now().Format("20060102-150405")
	content, err := os.ReadFile(path)
	if err == nil {
		err = os.WriteFile(backup, content, 0o600)
	}
	if err != nil {
		return fmt.Errorf("copy the database: %w", err)
	}
	if _, err := storage.Init(path, task.Models()...); err != nil {
		// A migration that failed can leave a part of its changes.
		if restore := os.WriteFile(path, content, 0o600); restore != nil {
			return fmt.Errorf("%w. The database could not be put back (%v). The copy of the database from before is %s", err, restore, backup)
		}
		return fmt.Errorf("%w. The database is as it was before. Its copy is %s", err, backup)
	}
	return write(std, "✓ Database updated: "+path+"\nCopy of the database: "+backup+"\nDelete it when the new version works for you.")
}

// refreshSkills writes the skills again for the agents that have them.
func refreshSkills(std streams) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	lines, err := setup.Refresh(home, skills.Files)
	if err != nil {
		return err
	}
	return write(std, strings.Join(lines, "\n"))
}
