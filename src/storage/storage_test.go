package storage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type parent struct {
	ID uint
}

type child struct {
	ID       uint
	ParentID uint
	Parent   *parent `gorm:"constraint:OnDelete:CASCADE"`
	Label    string  `gorm:"index:idx_children_label"`
}

type oldChild struct {
	ID uint
}

func (oldChild) TableName() string { return "children" }

func initDB(t *testing.T, models ...any) (string, *gorm.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nested", "planus.db")
	if created, err := Init(path, models...); err != nil || !created {
		t.Fatalf("Init = %v, %v; want created", created, err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, db
}

func TestPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PLANUS_DB", "")
	if got, err := Path(); err != nil || got != filepath.Join(home, ".planus", "planus.db") {
		t.Fatalf("Path() = %q, %v; want ~/.planus/planus.db", got, err)
	}
	custom := filepath.Join(home, "custom", "todo.db")
	t.Setenv("PLANUS_DB", custom)
	if got, err := Path(); err != nil || got != custom {
		t.Fatalf("Path() = %q, %v; want PLANUS_DB", got, err)
	}
	t.Setenv("PLANUS_DB", "")
	t.Setenv("HOME", "")
	if got, err := Path(); err == nil {
		t.Fatalf("Path() without a home = %q, want an error", got)
	}
}

func TestInitKeepsData(t *testing.T) {
	path, db := initDB(t, &parent{})
	if err := db.Create(&parent{}).Error; err != nil {
		t.Fatalf("table not migrated: %v", err)
	}
	if created, err := Init(path, &parent{}, &child{}); err != nil || created {
		t.Fatalf("second Init = %v, %v; want not created", created, err)
	}
	var count int64
	if err := db.Model(&parent{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("count after second Init = %d, %v; want 1", count, err)
	}
	if !db.Migrator().HasTable(&child{}) {
		t.Fatal("second Init did not create the new table")
	}
}

func TestConnectionSettings(t *testing.T) {
	path, db := initDB(t, &parent{}, &child{})
	var foreignKeys, busy int
	if err := db.Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error; err != nil || foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, %v; want 1", foreignKeys, err)
	}
	if err := db.Raw("PRAGMA busy_timeout").Scan(&busy).Error; err != nil || busy != 5000 {
		t.Fatalf("busy_timeout = %d, %v; want 5000", busy, err)
	}

	// Foreign keys work: no child without its parent, and a delete cascades.
	if err := db.Create(&child{ParentID: 99}).Error; err == nil {
		t.Fatal("created a child of a missing parent")
	}
	p := parent{}
	if err := db.Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&child{ParentID: p.ID}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&p).Error; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&child{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("children after the delete of the parent = %d, %v; want 0", count, err)
	}

	// A transaction takes the write lock when it begins: another
	// connection that does not wait cannot write.
	other, err := gorm.Open(sqlite.Open(path+"?_busy_timeout=1"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	if err := other.Exec("INSERT INTO parents DEFAULT VALUES").Error; err == nil {
		t.Fatal("another connection wrote during a transaction that only began")
	}
	if err := tx.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	if err := other.Exec("INSERT INTO parents DEFAULT VALUES").Error; err != nil {
		t.Fatalf("write after the rollback: %v", err)
	}
}

// A second writer waits for the first one: the CLI and the MCP server
// write to the same file.
func TestSecondWriterWaits(t *testing.T) {
	path, db := initDB(t, &parent{})
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	committed := make(chan error)
	go func() {
		time.Sleep(300 * time.Millisecond)
		committed <- tx.Create(&parent{}).Commit().Error
	}()
	start := time.Now()
	if err := other.Create(&parent{}).Error; err != nil {
		t.Fatalf("the second writer did not wait: %v", err)
	}
	if waited := time.Since(start); waited < 200*time.Millisecond {
		t.Fatalf("the second writer waited %v, want the time of the first one", waited)
	}
	if err := <-committed; err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&parent{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("parents = %d, %v; want 2", count, err)
	}
}

func TestOpenNeedsInit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "planus.db")
	if _, err := Open(path); !errors.Is(err, ErrNotInitialized) {
		t.Fatalf("Open of a missing database error = %v, want ErrNotInitialized", err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatalf("Open created the directory: %v", err)
	}
}

func TestBadPaths(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("this is not a database, it is only a text file"), 0o600); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	readOnly, _ := initDB(t, &parent{})
	if err := os.Chmod(readOnly, 0o400); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"a read-only file":    readOnly,
		"below a file":        filepath.Join(file, "planus.db"),
		"a directory":         dir,
		"not a database":      file,
		"no right to make it": filepath.Join(locked, "sub", "planus.db"),
	} {
		if _, err := Init(path, &child{}); err == nil {
			t.Errorf("Init of %s gave no error", name)
		}
	}
	for name, path := range map[string]string{
		"below a file": filepath.Join(file, "planus.db"),
		"a directory":  dir,
	} {
		if _, err := Open(path); err == nil || errors.Is(err, ErrNotInitialized) {
			t.Errorf("Open of %s error = %v, want another error", name, err)
		}
	}
}

func TestPending(t *testing.T) {
	path, db := initDB(t, &parent{}, &oldChild{})
	if got, err := Pending(db, &parent{}, &oldChild{}); err != nil || len(got) != 0 {
		t.Fatalf("Pending for migrated models = %v, %v; want none", got, err)
	}
	type extra struct{ ID uint }
	got, err := Pending(db, &child{}, &extra{})
	want := []string{"column children.parent_id", "column children.label", "index idx_children_label", "table extras"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("Pending = %v, %v; want %v", got, err, want)
	}
	if _, err := Init(path, &child{}, &extra{}); err != nil {
		t.Fatal(err)
	}
	if got, err := Pending(db, &child{}, &extra{}); err != nil || len(got) != 0 {
		t.Fatalf("Pending after Init = %v, %v; want none", got, err)
	}
	if _, err := Pending(db, 1); err == nil {
		t.Fatal("Pending of a value that is not a model gave no error")
	}
}
