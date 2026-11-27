package store_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/matryer/is"

	"github.com/karatekaneen/shoppr/internal/store"
)

func householdIDs(hs []store.Household) []int64 {
	return mapSlice(hs, func(h store.Household) int64 { return h.ID })
}

func TestHouseholdsAreOnlyVisibleToMembers(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	anna := newUser(t, s, "anna@example.com")
	erik := newUser(t, s, "erik@example.com")

	annas, err := s.CreateHousehold(ctx(t), anna.ID, "Annas")
	is.NoErr(err)
	is.Equal(annas.Role, store.RoleOwner)
	_, err = s.CreateHousehold(ctx(t), anna.ID, "  ")
	is.True(err != nil) // a name is required

	mine, err := s.Households(ctx(t), anna.ID)
	is.NoErr(err)
	is.Equal(householdIDs(mine), []int64{annas.ID})

	theirs, err := s.Households(ctx(t), erik.ID)
	is.NoErr(err)
	is.Equal(len(theirs), 0) // Erik is not a member of anything

	_, err = s.Household(ctx(t), erik.ID, annas.ID)
	is.Equal(err, store.ErrNotFound)
	is.Equal(s.RenameHousehold(ctx(t), erik.ID, annas.ID, "Hacked"), store.ErrNotFound)
	_, err = s.Members(ctx(t), erik.ID, annas.ID)
	is.Equal(err, store.ErrNotFound)
	is.Equal(s.Invite(ctx(t), erik.ID, annas.ID, erik.ID), store.ErrNotFound) // cannot invite yourself in

	l, err := s.CreateList(ctx(t), annas.ID, "ICA")
	is.NoErr(err)
	_, _, err = s.ListForUser(ctx(t), erik.ID, l.ID)
	is.Equal(err, store.ErrNotFound)
	got, h, err := s.ListForUser(ctx(t), anna.ID, l.ID)
	is.NoErr(err)
	is.Equal(got.ID, l.ID)
	is.Equal(h.ID, annas.ID)
}

func TestInvitations(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	anna := newUser(t, s, "anna@example.com")
	erik := newUser(t, s, "erik@example.com")
	home, err := s.CreateHousehold(ctx(t), anna.ID, "Hemmet")
	is.NoErr(err)

	// Everyone can be found when inviting.
	users, err := s.Users(ctx(t))
	is.NoErr(err)
	is.Equal(len(users), 3) // owner from newStore, Anna and Erik

	is.NoErr(s.Invite(ctx(t), anna.ID, home.ID, erik.ID))
	is.NoErr(s.Invite(ctx(t), anna.ID, home.ID, erik.ID)) // inviting twice is harmless
	is.True(errors.Is(s.Invite(ctx(t), anna.ID, home.ID, anna.ID), store.ErrConflict))
	is.True(s.Invite(ctx(t), anna.ID, home.ID, 9999) != nil) // no such user

	pending, err := s.PendingInvitations(ctx(t), erik.ID)
	is.NoErr(err)
	is.Equal(len(pending), 1)
	is.Equal(pending[0].HouseholdName, "Hemmet")
	is.Equal(pending[0].InvitedByName, "anna")

	outgoing, err := s.HouseholdInvitations(ctx(t), anna.ID, home.ID)
	is.NoErr(err)
	is.Equal(len(outgoing), 1)
	is.Equal(outgoing[0].User.ID, erik.ID)

	// Only the invited user can accept.
	_, err = s.AcceptInvitation(ctx(t), anna.ID, pending[0].ID)
	is.Equal(err, store.ErrNotFound)

	joined, err := s.AcceptInvitation(ctx(t), erik.ID, pending[0].ID)
	is.NoErr(err)
	is.Equal(joined, home.ID)
	h, err := s.Household(ctx(t), erik.ID, home.ID)
	is.NoErr(err)
	is.Equal(h.Role, store.RoleMember)

	pending, err = s.PendingInvitations(ctx(t), erik.ID)
	is.NoErr(err)
	is.Equal(len(pending), 0)

	members, err := s.Members(ctx(t), erik.ID, home.ID)
	is.NoErr(err)
	is.Equal(len(members), 2)
	is.Equal(members[0].ID, anna.ID) // the owner first
	is.Equal(members[0].Role, store.RoleOwner)
}

func TestDeclineAndRevokeInvitations(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	anna := newUser(t, s, "anna@example.com")
	erik := newUser(t, s, "erik@example.com")
	home, err := s.CreateHousehold(ctx(t), anna.ID, "Hemmet")
	is.NoErr(err)

	is.NoErr(s.Invite(ctx(t), anna.ID, home.ID, erik.ID))
	pending, err := s.PendingInvitations(ctx(t), erik.ID)
	is.NoErr(err)
	is.NoErr(s.DeclineInvitation(ctx(t), erik.ID, pending[0].ID))
	_, err = s.Household(ctx(t), erik.ID, home.ID)
	is.Equal(err, store.ErrNotFound)

	is.NoErr(s.Invite(ctx(t), anna.ID, home.ID, erik.ID))
	pending, err = s.PendingInvitations(ctx(t), erik.ID)
	is.NoErr(err)
	is.Equal(s.RevokeInvitation(ctx(t), erik.ID, home.ID, pending[0].ID), store.ErrNotFound) // not a member
	is.NoErr(s.RevokeInvitation(ctx(t), anna.ID, home.ID, pending[0].ID))
	_, err = s.AcceptInvitation(ctx(t), erik.ID, pending[0].ID)
	is.Equal(err, store.ErrNotFound)
}

func TestArchiveHousehold(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	anna := newUser(t, s, "anna@example.com")
	erik := newUser(t, s, "erik@example.com")
	home, err := s.CreateHousehold(ctx(t), anna.ID, "Hemmet")
	is.NoErr(err)
	l, err := s.CreateList(ctx(t), home.ID, "ICA")
	is.NoErr(err)
	is.NoErr(s.Invite(ctx(t), anna.ID, home.ID, erik.ID))
	pending, err := s.PendingInvitations(ctx(t), erik.ID)
	is.NoErr(err)
	_, err = s.AcceptInvitation(ctx(t), erik.ID, pending[0].ID)
	is.NoErr(err)

	is.True(errors.Is(s.ArchiveHousehold(ctx(t), erik.ID, home.ID), store.ErrForbidden)) // only the owner
	is.NoErr(s.ArchiveHousehold(ctx(t), anna.ID, home.ID))

	for _, u := range []store.User{anna, erik} {
		hs, err := s.Households(ctx(t), u.ID)
		is.NoErr(err)
		is.Equal(len(hs), 0) // gone for everyone
		_, _, err = s.ListForUser(ctx(t), u.ID, l.ID)
		is.Equal(err, store.ErrNotFound)
	}

	archived, err := s.ArchivedHouseholds(ctx(t), anna.ID)
	is.NoErr(err)
	is.Equal(householdIDs(archived), []int64{home.ID})
	archived, err = s.ArchivedHouseholds(ctx(t), erik.ID)
	is.NoErr(err)
	is.Equal(len(archived), 0) // only the owner sees it to restore it

	is.True(errors.Is(s.RestoreHousehold(ctx(t), erik.ID, home.ID), store.ErrForbidden))
	is.NoErr(s.RestoreHousehold(ctx(t), anna.ID, home.ID))
	_, _, err = s.ListForUser(ctx(t), erik.ID, l.ID)
	is.NoErr(err) // the data survived
}

func TestRemoveMember(t *testing.T) {
	is := is.New(t)
	s, _ := newStore(t)
	anna := newUser(t, s, "anna@example.com")
	erik := newUser(t, s, "erik@example.com")
	lisa := newUser(t, s, "lisa@example.com")
	home, err := s.CreateHousehold(ctx(t), anna.ID, "Hemmet")
	is.NoErr(err)
	for _, u := range []store.User{erik, lisa} {
		is.NoErr(s.Invite(ctx(t), anna.ID, home.ID, u.ID))
		pending, err := s.PendingInvitations(ctx(t), u.ID)
		is.NoErr(err)
		_, err = s.AcceptInvitation(ctx(t), u.ID, pending[0].ID)
		is.NoErr(err)
	}

	is.True(errors.Is(s.RemoveMember(ctx(t), erik.ID, home.ID, lisa.ID), store.ErrForbidden)) // members cannot remove others
	is.True(errors.Is(s.RemoveMember(ctx(t), anna.ID, home.ID, anna.ID), store.ErrConflict))  // the owner cannot leave
	is.NoErr(s.RemoveMember(ctx(t), erik.ID, home.ID, erik.ID))                               // leaving
	is.NoErr(s.RemoveMember(ctx(t), anna.ID, home.ID, lisa.ID))                               // removed by the owner

	members, err := s.Members(ctx(t), anna.ID, home.ID)
	is.NoErr(err)
	is.Equal(len(members), 1)
	_, err = s.Household(ctx(t), lisa.ID, home.ID)
	is.Equal(err, store.ErrNotFound)
}

// TestMigrateSingleHouseholdDatabase upgrades a database created before
// multi-tenancy and checks that nobody loses access to anything.
func TestMigrateSingleHouseholdDatabase(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "old.db")

	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)")
	is.NoErr(err)
	for _, name := range []string{"0001_init.sql", "0002_trip_cost.sql"} {
		script, err := os.ReadFile(filepath.Join("migrations", name))
		is.NoErr(err)
		_, err = db.Exec(string(script))
		is.NoErr(err)
	}
	_, err = db.Exec(`
		PRAGMA user_version = 2;
		INSERT INTO users (id, household_id, name, email, created_at) VALUES
			(1, 1, 'Anna', 'anna@example.com', 100),
			(2, 1, 'Erik', 'erik@example.com', 200);
		INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ('h', 2, 99999999999);
		INSERT INTO lists (id, household_id, name, created_at) VALUES (1, 1, 'ICA', 50);
		INSERT INTO trips (id, list_id, status, created_at) VALUES (1, 1, 'planned', 50);
		INSERT INTO items (trip_id, name, added_by, created_at) VALUES (1, 'Mjölk', 2, 60);`)
	is.NoErr(err)
	is.NoErr(db.Close())

	s, err := store.Open(ctx(t), path)
	is.NoErr(err)
	defer s.Close()

	erik, err := s.SessionUser(ctx(t), "h")
	is.NoErr(err) // sessions survive the users table being rebuilt
	is.Equal(erik.Name, "Erik")

	hs, err := s.Households(ctx(t), erik.ID)
	is.NoErr(err)
	is.Equal(len(hs), 1)
	is.Equal(hs[0].Name, "Hemmet") // renamed from the English default
	is.Equal(hs[0].Role, store.RoleMember)
	is.Equal(hs[0].CreatedBy, int64(1))

	annas, err := s.Households(ctx(t), 1)
	is.NoErr(err)
	is.Equal(annas[0].Role, store.RoleOwner) // the first user owns it

	_, _, err = s.ListForUser(ctx(t), erik.ID, 1)
	is.NoErr(err)
	items := currentItems(t, s, 1)
	is.Equal(items[0].AddedByName, "Erik") // foreign keys to users still work

	_, err = s.UpsertUser(ctx(t), "lisa@example.com", "Lisa")
	is.NoErr(err) // new users can be created without a household
}

func TestMigrateFreshDatabaseHasNoHouseholds(t *testing.T) {
	is := is.New(t)
	s, err := store.Open(ctx(t), filepath.Join(t.TempDir(), "fresh.db"))
	is.NoErr(err)
	defer s.Close()
	u, err := s.UpsertUser(ctx(t), "anna@example.com", "")
	is.NoErr(err)
	hs, err := s.Households(ctx(t), u.ID)
	is.NoErr(err)
	is.Equal(len(hs), 0)
}
