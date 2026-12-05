package web

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web/views"
)

func householdURL(id int64) string { return fmt.Sprintf("/households/%d", id) }

// householdFromPath loads the active household named by the {household} path
// value, provided the user is a member of it.
func (s *Server) householdFromPath(r *http.Request, u store.User) (store.Household, error) {
	id, err := pathID(r, "household")
	if err != nil {
		return store.Household{}, err
	}
	return s.store.Household(r.Context(), u.ID, id)
}

func (s *Server) createHousehold(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.store.CreateHousehold(r.Context(), u.ID, r.FormValue("name"))
	if err != nil {
		return err
	}
	return s.selectAndGoHome(w, r, u, h.ID)
}

// selectAndGoHome makes a household the current one and shows it.
func (s *Server) selectAndGoHome(w http.ResponseWriter, r *http.Request, u store.User, householdID int64) error {
	if err := s.store.SelectHousehold(r.Context(), u.ID, householdID); err != nil {
		return err
	}
	redirect(w, r, "/")
	return nil
}

// householdsPage lists the user's households, with invitations, a form for a
// new household and the archived households the user can restore.
func (s *Server) householdsPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	ctx := r.Context()
	var (
		v   views.HouseholdsView
		err error
	)
	if v.Invitations, err = s.store.PendingInvitations(ctx, u.ID); err != nil {
		return err
	}
	if v.Households, err = s.store.Households(ctx, u.ID); err != nil {
		return err
	}
	if v.Archived, err = s.store.ArchivedHouseholds(ctx, u.ID); err != nil {
		return err
	}
	page := s.page(r, u, "Hushåll")
	v.Current = page.Current
	return s.render(w, r, http.StatusOK, views.HouseholdsPage(page, v))
}

// selectHousehold switches the start page to another household.
func (s *Server) selectHousehold(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	return s.selectAndGoHome(w, r, u, h.ID)
}

func (s *Server) householdPage(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	ctx := r.Context()
	members, err := s.store.Members(ctx, u.ID, h.ID)
	if err != nil {
		return err
	}
	invitations, err := s.store.HouseholdInvitations(ctx, u.ID, h.ID)
	if err != nil {
		return err
	}
	users, err := s.store.Users(ctx)
	if err != nil {
		return err
	}

	// Anyone can be invited except members and people already invited.
	taken := map[int64]bool{}
	for _, m := range members {
		taken[m.ID] = true
	}
	for _, inv := range invitations {
		taken[inv.User.ID] = true
	}
	invitable := slices.DeleteFunc(users, func(other store.User) bool { return taken[other.ID] })

	view := views.HouseholdView{Household: h, Members: members, Invitations: invitations, Invitable: invitable}
	return s.render(w, r, http.StatusOK, views.HouseholdPage(s.page(r, u, h.Name), view))
}

func (s *Server) renameHousehold(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.RenameHousehold(r.Context(), u.ID, h.ID, r.FormValue("name")); err != nil {
		return err
	}
	redirect(w, r, householdURL(h.ID))
	return nil
}

func (s *Server) archiveHousehold(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	if err := s.store.ArchiveHousehold(r.Context(), u.ID, h.ID); err != nil {
		return err
	}
	s.log.InfoContext(r.Context(), "household archived", "household_id", h.ID, "user_id", u.ID)
	redirect(w, r, "/")
	return nil
}

// restoreHousehold takes the id from the path directly: an archived household
// is not found by householdFromPath. The store checks ownership.
func (s *Server) restoreHousehold(w http.ResponseWriter, r *http.Request, u store.User) error {
	id, err := pathID(r, "household")
	if err != nil {
		return err
	}
	if err := s.store.RestoreHousehold(r.Context(), u.ID, id); err != nil {
		return err
	}
	s.log.InfoContext(r.Context(), "household restored", "household_id", id, "user_id", u.ID)
	return s.selectAndGoHome(w, r, u, id)
}

func (s *Server) createList(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	l, err := s.store.CreateList(r.Context(), h.ID, r.FormValue("name"))
	if err != nil {
		return err
	}
	redirect(w, r, listURL(l.ID))
	return nil
}

func (s *Server) invite(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	inviteeID, err := formID(r, "user")
	if err != nil {
		return err
	}
	if err := s.store.Invite(r.Context(), u.ID, h.ID, inviteeID); err != nil {
		return err
	}
	redirect(w, r, householdURL(h.ID))
	return nil
}

func (s *Server) revokeInvitation(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	id, err := pathID(r, "invitation")
	if err != nil {
		return err
	}
	if err := s.store.RevokeInvitation(r.Context(), u.ID, h.ID, id); err != nil {
		return err
	}
	redirect(w, r, householdURL(h.ID))
	return nil
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request, u store.User) error {
	h, err := s.householdFromPath(r, u)
	if err != nil {
		return err
	}
	memberID, err := pathID(r, "user")
	if err != nil {
		return err
	}
	if err := s.store.RemoveMember(r.Context(), u.ID, h.ID, memberID); err != nil {
		return err
	}
	if memberID == u.ID {
		redirect(w, r, "/") // left the household
		return nil
	}
	redirect(w, r, householdURL(h.ID))
	return nil
}

func (s *Server) acceptInvitation(w http.ResponseWriter, r *http.Request, u store.User) error {
	id, err := pathID(r, "invitation")
	if err != nil {
		return err
	}
	householdID, err := s.store.AcceptInvitation(r.Context(), u.ID, id)
	if err != nil {
		return err
	}
	return s.selectAndGoHome(w, r, u, householdID)
}

func (s *Server) declineInvitation(w http.ResponseWriter, r *http.Request, u store.User) error {
	id, err := pathID(r, "invitation")
	if err != nil {
		return err
	}
	if err := s.store.DeclineInvitation(r.Context(), u.ID, id); err != nil {
		return err
	}
	redirect(w, r, "/")
	return nil
}
