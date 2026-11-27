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
	if _, err := s.store.CreateHousehold(r.Context(), u.ID, r.FormValue("name")); err != nil {
		return err
	}
	redirect(w, r, "/")
	return nil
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
	return s.render(w, r, http.StatusOK, views.HouseholdPage(s.page(u, h.Name), view))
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
	redirect(w, r, "/")
	return nil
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
	if _, err := s.store.AcceptInvitation(r.Context(), u.ID, id); err != nil {
		return err
	}
	redirect(w, r, "/")
	return nil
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
