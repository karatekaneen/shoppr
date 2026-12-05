package store_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/matryer/is"
)

// migrations returns the names of the embedded migrations in order.
func migrations(t *testing.T) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// oldDatabase creates a database migrated up to and including version.
func oldDatabase(t *testing.T, path string, version int) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range migrations(t)[:version] {
		script, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(script)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := db.Exec("PRAGMA user_version = " + strconv.Itoa(version)); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestMigrateToTodoLists(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "v3.db")
	db := oldDatabase(t, path, 3)
	_, err := db.Exec(`
		INSERT INTO users (id, name, email, created_at) VALUES (1, 'Anna', 'anna@example.com', 100);
		INSERT INTO households (id, name, created_by, created_at) VALUES (1, 'Hemmet', 1, 100);
		INSERT INTO household_members (household_id, user_id, role, joined_at) VALUES (1, 1, 'owner', 100);
		INSERT INTO lists (id, household_id, name, created_at) VALUES (1, 1, 'ICA', 100);
		INSERT INTO trips (id, list_id, status, created_at) VALUES (1, 1, 'planned', 100);
		INSERT INTO items (trip_id, name, added_by, created_at) VALUES (1, 'Mjölk', 1, 100);`)
	is.NoErr(err)
	is.NoErr(db.Close())

	s, err := store.Open(ctx(t), path)
	is.NoErr(err)
	defer s.Close()

	// The shopping list is intact and to-do lists work.
	items := currentItems(t, s, 1)
	is.Equal(items[0].Name, "Mjölk")
	l, err := s.CreateTodoList(ctx(t), 1, "Hemmet")
	is.NoErr(err)
	_, err = s.CreateTask(ctx(t), 1, l.ID, 1, store.TaskInput{Title: "Städa", AssigneeID: 1})
	is.NoErr(err)

	// A copy from before the migration was kept next to the database.
	_, err = os.Stat(path + ".pre-v3.bak")
	is.NoErr(err)
}

func TestNoBackupOfAFreshDatabase(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "fresh.db")
	s, err := store.Open(ctx(t), path)
	is.NoErr(err)
	is.NoErr(s.Close())
	backups, err := filepath.Glob(path + ".pre-v*.bak")
	is.NoErr(err)
	is.Equal(len(backups), 0)

	// Nor when nothing is pending.
	s, err = store.Open(ctx(t), path)
	is.NoErr(err)
	is.NoErr(s.Close())
	backups, err = filepath.Glob(path + ".pre-v*.bak")
	is.NoErr(err)
	is.Equal(len(backups), 0)
}

func TestOnlyTheLatestBackupsAreKept(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "old.db")
	// Leftovers from earlier upgrades.
	for _, v := range []string{"0", "1", "2"} {
		is.NoErr(os.WriteFile(path+".pre-v"+v+".bak", []byte("old"), 0o600))
	}
	is.NoErr(oldDatabase(t, path, 3).Close())

	s, err := store.Open(ctx(t), path)
	is.NoErr(err)
	is.NoErr(s.Close())
	backups, err := filepath.Glob(path + ".pre-v*.bak")
	is.NoErr(err)
	is.Equal(backups, []string{path + ".pre-v1.bak", path + ".pre-v2.bak", path + ".pre-v3.bak"})
}

func TestBackupCanBeTurnedOff(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "old.db")
	is.NoErr(oldDatabase(t, path, 3).Close())
	s, err := store.Open(ctx(t), path, store.WithoutBackup())
	is.NoErr(err)
	is.NoErr(s.Close())
	_, err = os.Stat(path + ".pre-v3.bak")
	is.True(os.IsNotExist(err))
}

func TestNewerSchemaIsRefused(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "new.db")
	s, err := store.Open(ctx(t), path)
	is.NoErr(err)
	is.NoErr(s.Close())

	// A newer build migrated the database further than this one knows.
	db, err := sql.Open("sqlite", "file:"+path)
	is.NoErr(err)
	_, err = db.Exec("PRAGMA user_version = 99")
	is.NoErr(err)
	is.NoErr(db.Close())

	_, err = store.Open(ctx(t), path)
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "newer than this build supports"))
}
