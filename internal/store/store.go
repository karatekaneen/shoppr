// Package store persists households, shopping lists, trips and items in SQLite.
//
// Households are the tenants. Every query that touches list data is scoped to
// a household, and every household is reached through the memberships of the
// signed in user, so users only ever see households they belong to.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite" // Registers the "sqlite" database/sql driver.
)

var (
	// ErrNotFound is returned when a row does not exist or belongs to another household.
	ErrNotFound = errors.New("not found")
	// ErrInvalid is returned when input fails validation.
	ErrInvalid = errors.New("invalid input")
	// ErrConflict is returned when an operation does not fit the current state.
	ErrConflict = errors.New("conflict")
	// ErrForbidden is returned when a member lacks the role an operation needs.
	ErrForbidden = errors.New("forbidden")
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Store is the data access layer. It is safe for concurrent use.
type Store struct {
	db  *sql.DB
	now func() time.Time
	log *slog.Logger
	// backups is how many copies of the database to keep from before
	// migrations; 0 turns backups off.
	backups int
}

// Option configures a Store.
type Option func(*Store)

// WithClock overrides the time source, which is useful in tests.
func WithClock(now func() time.Time) Option {
	return func(s *Store) { s.now = now }
}

// WithLogger logs migrations and backups to log.
func WithLogger(log *slog.Logger) Option {
	return func(s *Store) { s.log = log }
}

// WithoutBackup turns off the copy of the database taken before migrations.
func WithoutBackup() Option {
	return func(s *Store) { s.backups = 0 }
}

// keepBackups is how many pre-migration copies are kept.
const keepBackups = 3

// Open opens (or creates) the SQLite database at path and applies migrations.
// Before migrating a database that has data, it saves a copy next to it
// named <path>.pre-v<version>.bak; the three most recent copies are kept.
// A database migrated by a newer version of the app is refused.
func Open(ctx context.Context, path string, opts ...Option) (*Store, error) {
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "synchronous(NORMAL)")
	q.Set("_txlock", "immediate")
	dsn := "file:" + path + "?" + q.Encode()

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	s := &Store{db: db, now: time.Now, log: slog.New(slog.DiscardHandler), backups: keepBackups}
	for _, opt := range opts {
		opt(s)
	}
	if err := s.migrate(ctx, path); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// migrate applies every embedded migration newer than PRAGMA user_version.
func (s *Store) migrate(ctx context.Context, path string) error {
	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	slices.Sort(names)

	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	latest := len(names)
	if version > latest {
		// An older build started against a database a newer build migrated.
		// It would run against a schema it does not know.
		return fmt.Errorf("database schema version %d is newer than this build supports (%d): "+
			"run a newer version, or restore %s from before the upgrade", version, latest, backupPath(path, latest))
	}
	if version == latest {
		return nil
	}

	s.log.InfoContext(ctx, "migrating database", "from", version, "to", latest)
	if version > 0 && s.backups > 0 {
		if err := s.backup(ctx, path, version); err != nil {
			return err
		}
	}
	for i, name := range names {
		target := i + 1
		if target <= version {
			continue
		}
		script, err := migrationFS.ReadFile(name)
		if err != nil {
			return err
		}
		if err := s.applyMigration(ctx, string(script), target); err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		s.log.InfoContext(ctx, "applied migration", "name", filepath.Base(name), "version", target)
	}
	return nil
}

// backupPath is where the copy of the database from before migrating away
// from version is kept.
func backupPath(path string, version int) string {
	return fmt.Sprintf("%s.pre-v%d.bak", path, version)
}

// backup copies the database before it is migrated away from version, and
// removes all but the most recent copies. VACUUM INTO writes a consistent
// copy even while the database is in WAL mode.
func (s *Store) backup(ctx context.Context, path string, version int) error {
	dest := backupPath(path, version)
	if err := os.Remove(dest); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove old backup: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", dest); err != nil {
		return fmt.Errorf("back up database before migrating: %w", err)
	}
	s.log.InfoContext(ctx, "backed up database before migrating", "path", dest)

	old, err := filepath.Glob(path + ".pre-v*.bak")
	if err != nil {
		return err
	}
	versionOf := func(p string) int {
		v, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(p, path+".pre-v"), ".bak"))
		return v
	}
	slices.SortFunc(old, func(a, b string) int { return versionOf(b) - versionOf(a) })
	for _, p := range old[min(len(old), s.backups):] {
		if err := os.Remove(p); err != nil {
			return fmt.Errorf("remove old backup: %w", err)
		}
		s.log.InfoContext(ctx, "removed old backup", "path", p)
	}
	return nil
}

// applyMigration runs a migration script in a transaction with foreign key
// enforcement turned off, so that tables can be rebuilt, and verifies the
// foreign keys before committing. This is SQLite's documented procedure for
// schema changes that ALTER TABLE cannot do.
func (s *Store) applyMigration(ctx context.Context, script string, version int) (err error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer func() {
		if _, onErr := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON"); onErr != nil && err == nil {
			err = onErr
		}
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, script); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	violation := rows.Next()
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if violation {
		return errors.New("migration leaves foreign key violations")
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// unix converts a time to the integer representation stored in the database.
func unix(t time.Time) int64 { return t.Unix() }

func fromUnix(v int64) time.Time { return time.Unix(v, 0).UTC() }

func fromNullUnix(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.Unix(v.Int64, 0).UTC()
}

// cleanName trims and collapses whitespace in a user supplied name.
func cleanName(name string) string {
	return strings.Join(strings.Fields(name), " ")
}

func validName(name string) (string, error) {
	name = cleanName(name)
	if name == "" {
		return "", fmt.Errorf("%w: name is required", ErrInvalid)
	}
	if len([]rune(name)) > 100 {
		return "", fmt.Errorf("%w: name is too long", ErrInvalid)
	}
	return name, nil
}

// notFound maps sql.ErrNoRows to ErrNotFound.
func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// requireAffected returns ErrNotFound when an update or delete touched no rows.
func requireAffected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
