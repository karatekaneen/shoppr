package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// User is a person who can sign in.
type User struct {
	ID          int64
	HouseholdID int64
	Name        string
	Email       string
}

// CreateHousehold creates a household (tenant) and returns its id.
func (s *Store) CreateHousehold(ctx context.Context, name string) (int64, error) {
	name, err := validName(name)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.db.QueryRowContext(ctx, `INSERT INTO households (name) VALUES (?) RETURNING id`, name).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("create household: %w", err)
	}
	return id, nil
}

// UpsertUser creates the user with the given email or updates its name.
// New users join householdID; existing users keep their household.
func (s *Store) UpsertUser(ctx context.Context, householdID int64, email, name string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return User{}, fmt.Errorf("%w: email is required", ErrInvalid)
	}
	name = cleanName(name)
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}

	var u User
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO users (household_id, name, email, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (email) DO UPDATE SET name = excluded.name
		RETURNING id, household_id, name, email`,
		householdID, name, email, unix(s.now()),
	).Scan(&u.ID, &u.HouseholdID, &u.Name, &u.Email)
	if err != nil {
		return User{}, fmt.Errorf("upsert user: %w", err)
	}
	return u, nil
}

// CreateSession stores a session identified by the hash of its token.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, expires time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (?, ?, ?)`,
		tokenHash, userID, unix(expires))
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

// SessionUser returns the user of a valid, unexpired session.
func (s *Store) SessionUser(ctx context.Context, tokenHash string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.household_id, u.name, u.email
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ? AND s.expires_at > ?`,
		tokenHash, unix(s.now()),
	).Scan(&u.ID, &u.HouseholdID, &u.Name, &u.Email)
	if err != nil {
		return User{}, notFound(err)
	}
	return u, nil
}

// DeleteSession removes a session. Deleting a missing session is not an error.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// DeleteExpiredSessions removes all sessions that have expired.
func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, unix(s.now()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// scanner is implemented by *sql.Row and *sql.Rows.
type scanner interface {
	Scan(dest ...any) error
}
