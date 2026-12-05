package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Role is what a member may do in a household.
type Role string

// Roles. The owner created the household and is the only one who can archive
// or restore it and remove other members.
const (
	RoleOwner  Role = "owner"
	RoleMember Role = "member"
)

// Household is a tenant: a group of people sharing shopping lists.
type Household struct {
	ID         int64
	Name       string
	CreatedBy  int64
	CreatedAt  time.Time
	ArchivedAt time.Time
	// Role is the role of the user the household was loaded for.
	Role Role
}

// Archived reports whether the household has been archived (soft deleted).
func (h Household) Archived() bool { return !h.ArchivedAt.IsZero() }

// IsOwner reports whether the user the household was loaded for owns it.
func (h Household) IsOwner() bool { return h.Role == RoleOwner }

// Member is a user's membership of a household.
type Member struct {
	User
	Role     Role
	JoinedAt time.Time
}

// Invitation asks a user to join a household.
type Invitation struct {
	ID            int64
	HouseholdID   int64
	HouseholdName string
	User          User
	InvitedByName string
	CreatedAt     time.Time
}

const householdColumns = `h.id, h.name, COALESCE(h.created_by, 0), h.created_at, h.archived_at, m.role`

func scanHousehold(row scanner) (Household, error) {
	var (
		h        Household
		created  int64
		archived sql.NullInt64
	)
	if err := row.Scan(&h.ID, &h.Name, &h.CreatedBy, &created, &archived, &h.Role); err != nil {
		return Household{}, err
	}
	h.CreatedAt = fromUnix(created)
	h.ArchivedAt = fromNullUnix(archived)
	return h, nil
}

func (s *Store) queryHouseholds(ctx context.Context, query string, args ...any) ([]Household, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query households: %w", err)
	}
	defer rows.Close()
	var households []Household
	for rows.Next() {
		h, err := scanHousehold(rows)
		if err != nil {
			return nil, err
		}
		households = append(households, h)
	}
	return households, rows.Err()
}

// CreateHousehold creates a household owned by userID.
func (s *Store) CreateHousehold(ctx context.Context, userID int64, name string) (Household, error) {
	name, err := validName(name)
	if err != nil {
		return Household{}, err
	}
	now := s.now()
	h := Household{Name: name, CreatedBy: userID, CreatedAt: fromUnix(unix(now)), Role: RoleOwner}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			`INSERT INTO households (name, created_by, created_at) VALUES (?, ?, ?) RETURNING id`,
			name, userID, unix(now)).Scan(&h.ID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO household_members (household_id, user_id, role, joined_at) VALUES (?, ?, ?, ?)`,
			h.ID, userID, RoleOwner, unix(now))
		return err
	})
	if err != nil {
		return Household{}, fmt.Errorf("create household: %w", err)
	}
	return h, nil
}

// Households returns the active households the user is a member of.
func (s *Store) Households(ctx context.Context, userID int64) ([]Household, error) {
	return s.queryHouseholds(ctx, `
		SELECT `+householdColumns+`
		FROM households h
		JOIN household_members m ON m.household_id = h.id AND m.user_id = ?
		WHERE h.archived_at IS NULL
		ORDER BY h.name COLLATE NOCASE, h.id`, userID)
}

// ArchivedHouseholds returns the archived households the user owns, newest
// first, so that they can be restored.
func (s *Store) ArchivedHouseholds(ctx context.Context, userID int64) ([]Household, error) {
	return s.queryHouseholds(ctx, `
		SELECT `+householdColumns+`
		FROM households h
		JOIN household_members m ON m.household_id = h.id AND m.user_id = ?
		WHERE h.archived_at IS NOT NULL AND m.role = 'owner'
		ORDER BY h.archived_at DESC, h.id`, userID)
}

// Household returns an active household the user is a member of. Households
// the user is not a member of are reported as not found.
func (s *Store) Household(ctx context.Context, userID, householdID int64) (Household, error) {
	return household(ctx, s.db, userID, householdID, false)
}

func household(ctx context.Context, q querier, userID, householdID int64, includeArchived bool) (Household, error) {
	h, err := scanHousehold(q.QueryRowContext(ctx, `
		SELECT `+householdColumns+`
		FROM households h
		JOIN household_members m ON m.household_id = h.id AND m.user_id = ?
		WHERE h.id = ? AND (? OR h.archived_at IS NULL)`,
		userID, householdID, includeArchived))
	if err != nil {
		return Household{}, notFound(err)
	}
	return h, nil
}

// CurrentHousehold returns the household the user last chose, or, when that
// is gone, their first active household. A user without households gets
// ErrNotFound.
func (s *Store) CurrentHousehold(ctx context.Context, userID int64) (Household, error) {
	var id sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT current_household_id FROM users WHERE id = ?`, userID).Scan(&id)
	if err != nil {
		return Household{}, notFound(err)
	}
	if id.Valid {
		h, err := s.Household(ctx, userID, id.Int64)
		if !errors.Is(err, ErrNotFound) {
			return h, err
		}
	}
	households, err := s.Households(ctx, userID)
	if err != nil {
		return Household{}, err
	}
	if len(households) == 0 {
		return Household{}, ErrNotFound
	}
	return households[0], nil
}

// SelectHousehold makes a household the user's current one.
func (s *Store) SelectHousehold(ctx context.Context, userID, householdID int64) error {
	if _, err := s.Household(ctx, userID, householdID); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE users SET current_household_id = ? WHERE id = ?`, householdID, userID)
	return err
}

// RenameHousehold changes the name of a household. Any member may do this.
func (s *Store) RenameHousehold(ctx context.Context, userID, householdID int64, name string) error {
	name, err := validName(name)
	if err != nil {
		return err
	}
	if _, err := s.Household(ctx, userID, householdID); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE households SET name = ? WHERE id = ?`, name, householdID)
	return err
}

// ArchiveHousehold soft deletes a household: it and its lists disappear for
// every member until the owner restores it.
func (s *Store) ArchiveHousehold(ctx context.Context, userID, householdID int64) error {
	return s.setArchived(ctx, userID, householdID, true)
}

// RestoreHousehold undoes ArchiveHousehold.
func (s *Store) RestoreHousehold(ctx context.Context, userID, householdID int64) error {
	return s.setArchived(ctx, userID, householdID, false)
}

func (s *Store) setArchived(ctx context.Context, userID, householdID int64, archive bool) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		h, err := household(ctx, tx, userID, householdID, true)
		if err != nil {
			return err
		}
		if !h.IsOwner() {
			return fmt.Errorf("%w: only the owner can archive or restore a household", ErrForbidden)
		}
		if h.Archived() == archive {
			return nil
		}
		var archivedAt sql.NullInt64
		if archive {
			archivedAt = sql.NullInt64{Int64: unix(s.now()), Valid: true}
		}
		_, err = tx.ExecContext(ctx, `UPDATE households SET archived_at = ? WHERE id = ?`, archivedAt, householdID)
		return err
	})
}

// Members returns the members of a household the user belongs to, the owner
// first.
func (s *Store) Members(ctx context.Context, userID, householdID int64) ([]Member, error) {
	if _, err := s.Household(ctx, userID, householdID); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, u.name, u.email, m.role, m.joined_at
		FROM household_members m
		JOIN users u ON u.id = m.user_id
		WHERE m.household_id = ?
		ORDER BY m.role = 'owner' DESC, u.name COLLATE NOCASE, u.id`, householdID)
	if err != nil {
		return nil, fmt.Errorf("query members: %w", err)
	}
	defer rows.Close()
	var members []Member
	for rows.Next() {
		var (
			m      Member
			joined int64
		)
		if err := rows.Scan(&m.ID, &m.Name, &m.Email, &m.Role, &joined); err != nil {
			return nil, err
		}
		m.JoinedAt = fromUnix(joined)
		members = append(members, m)
	}
	return members, rows.Err()
}

// RemoveMember removes a member from a household. The owner may remove
// anyone but themselves; other members may only remove themselves (leave).
func (s *Store) RemoveMember(ctx context.Context, userID, householdID, memberID int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		h, err := household(ctx, tx, userID, householdID, false)
		if err != nil {
			return err
		}
		switch {
		case memberID == userID && h.IsOwner():
			return fmt.Errorf("%w: the owner cannot leave the household, archive it instead", ErrConflict)
		case memberID != userID && !h.IsOwner():
			return fmt.Errorf("%w: only the owner can remove members", ErrForbidden)
		}
		if err := requireAffected(tx.ExecContext(ctx,
			`DELETE FROM household_members WHERE household_id = ? AND user_id = ?`, householdID, memberID)); err != nil {
			return err
		}
		// Tasks are only assigned to members. A foreign key against the
		// membership cannot do this: SQLite would also clear household_id.
		_, err = tx.ExecContext(ctx, `
			UPDATE tasks SET assignee_id = NULL
			WHERE assignee_id = ? AND todo_list_id IN (SELECT id FROM todo_lists WHERE household_id = ?)`,
			memberID, householdID)
		return err
	})
}

// Invite invites a user to a household. Any member may invite. Inviting
// someone who is already invited is a no-op; inviting a member is a conflict.
func (s *Store) Invite(ctx context.Context, inviterID, householdID, inviteeID int64) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := household(ctx, tx, inviterID, householdID, false); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = ?)`, inviteeID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return fmt.Errorf("%w: no such user", ErrInvalid)
		}
		var member bool
		err := tx.QueryRowContext(ctx,
			`SELECT EXISTS (SELECT 1 FROM household_members WHERE household_id = ? AND user_id = ?)`,
			householdID, inviteeID).Scan(&member)
		if err != nil {
			return err
		}
		if member {
			return fmt.Errorf("%w: the user is already a member", ErrConflict)
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO invitations (household_id, user_id, invited_by, created_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT (household_id, user_id) DO NOTHING`,
			householdID, inviteeID, inviterID, unix(s.now()))
		return err
	})
}

const invitationColumns = `i.id, i.household_id, h.name, u.id, u.name, u.email, COALESCE(b.name, ''), i.created_at`

func (s *Store) queryInvitations(ctx context.Context, query string, args ...any) ([]Invitation, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query invitations: %w", err)
	}
	defer rows.Close()
	var invitations []Invitation
	for rows.Next() {
		var (
			inv     Invitation
			created int64
		)
		err := rows.Scan(&inv.ID, &inv.HouseholdID, &inv.HouseholdName,
			&inv.User.ID, &inv.User.Name, &inv.User.Email, &inv.InvitedByName, &created)
		if err != nil {
			return nil, err
		}
		inv.CreatedAt = fromUnix(created)
		invitations = append(invitations, inv)
	}
	return invitations, rows.Err()
}

// PendingInvitations returns the invitations the user has received to active
// households, newest first.
func (s *Store) PendingInvitations(ctx context.Context, userID int64) ([]Invitation, error) {
	return s.queryInvitations(ctx, `
		SELECT `+invitationColumns+`
		FROM invitations i
		JOIN households h ON h.id = i.household_id AND h.archived_at IS NULL
		JOIN users u ON u.id = i.user_id
		LEFT JOIN users b ON b.id = i.invited_by
		WHERE i.user_id = ?
		ORDER BY i.created_at DESC, i.id DESC`, userID)
}

// HouseholdInvitations returns the pending invitations of a household the
// user is a member of.
func (s *Store) HouseholdInvitations(ctx context.Context, userID, householdID int64) ([]Invitation, error) {
	if _, err := s.Household(ctx, userID, householdID); err != nil {
		return nil, err
	}
	return s.queryInvitations(ctx, `
		SELECT `+invitationColumns+`
		FROM invitations i
		JOIN households h ON h.id = i.household_id
		JOIN users u ON u.id = i.user_id
		LEFT JOIN users b ON b.id = i.invited_by
		WHERE i.household_id = ?
		ORDER BY u.name COLLATE NOCASE, i.id`, householdID)
}

// AcceptInvitation makes the invited user a member of the household.
func (s *Store) AcceptInvitation(ctx context.Context, userID, invitationID int64) (int64, error) {
	var householdID int64
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `
			SELECT i.household_id FROM invitations i
			JOIN households h ON h.id = i.household_id AND h.archived_at IS NULL
			WHERE i.id = ? AND i.user_id = ?`, invitationID, userID).Scan(&householdID)
		if err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM invitations WHERE id = ?`, invitationID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO household_members (household_id, user_id, role, joined_at)
			VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, householdID, userID, RoleMember, unix(s.now()))
		return err
	})
	return householdID, err
}

// DeclineInvitation removes an invitation the user has received.
func (s *Store) DeclineInvitation(ctx context.Context, userID, invitationID int64) error {
	return requireAffected(s.db.ExecContext(ctx,
		`DELETE FROM invitations WHERE id = ? AND user_id = ?`, invitationID, userID))
}

// RevokeInvitation removes a pending invitation. Any member may do this.
func (s *Store) RevokeInvitation(ctx context.Context, userID, householdID, invitationID int64) error {
	if _, err := s.Household(ctx, userID, householdID); err != nil {
		return err
	}
	return requireAffected(s.db.ExecContext(ctx,
		`DELETE FROM invitations WHERE id = ? AND household_id = ?`, invitationID, householdID))
}

// ListForUser returns a list in an active household the user is a member of,
// together with that household. Everything else is reported as not found.
func (s *Store) ListForUser(ctx context.Context, userID, listID int64) (List, Household, error) {
	var householdID int64
	err := s.db.QueryRowContext(ctx, `SELECT household_id FROM lists WHERE id = ?`, listID).Scan(&householdID)
	if err != nil {
		return List{}, Household{}, notFound(err)
	}
	h, err := s.Household(ctx, userID, householdID)
	if errors.Is(err, ErrNotFound) {
		return List{}, Household{}, ErrNotFound
	}
	if err != nil {
		return List{}, Household{}, err
	}
	l, err := s.List(ctx, householdID, listID)
	return l, h, err
}
