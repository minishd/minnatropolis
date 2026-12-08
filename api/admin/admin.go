package admin

import (
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"
	"github.com/minishd/minnatropolis/api/chat"
	"github.com/minishd/minnatropolis/api/room"
	"github.com/minishd/minnatropolis/api/web"
	"github.com/minishd/minnatropolis/api/webtypes"
	"github.com/minishd/minnatropolis/datastore"
)

type Handlers struct {
	ds *datastore.DataStore
	rh *room.Handler
	ch *chat.Handler
}

func NewHandlers(ds *datastore.DataStore, rh *room.Handler, ch *chat.Handler) *Handlers {
	return &Handlers{ds, rh, ch}
}

func (h *Handlers) HandleSearchUsers(w http.ResponseWriter, r *http.Request, st *datastore.SessionToken) (err error) {
	type searchUsersReq struct {
		Filters struct {
			Username      string                   // optional "starts with" filter
			UserID        uuid.UUID                // optional "equals" filter
			HasPunishment *webtypes.PunishmentType // optional "equals" filter
			SharesIPWith  uuid.UUID                // optional "equals" filter
			HasRole       *webtypes.Role           // optional "equals" filter
		}

		Sort struct {
			By    usersSortBy            `validate:"required"`
			Order webtypes.SortDirection `validate:"required"`
		}

		Page struct {
			PerPage uint64 `validate:"required,max=100"`
			Offset  uint64
		}
	}
	type punishmentDetail struct {
		StartedAt time.Time
		Type      webtypes.PunishmentType
		ExpiresAt *time.Time
		Reason    string
	}
	type userDetail struct {
		ID                uuid.UUID
		CreatedAt         time.Time
		Username          string
		LastVisitAt       time.Time
		LastSeenIP        *netip.Addr
		ModNote           string
		CurrentPunishment *punishmentDetail
		Role              webtypes.Role
	}
	type searchUsersRes struct {
		Results []userDetail
	}

	// Parse request
	req, err := web.ParseQuery[searchUsersReq](r)
	if err != nil {
		return
	}

	// Construct types
	var hp *datastore.PunishmentType
	var hr *datastore.Role
	if req.Filters.HasPunishment != nil {
		wpt := *req.Filters.HasPunishment
		pt := wpt.ToDS()
		hp = &pt
	}
	if req.Filters.HasRole != nil {
		wr := *req.Filters.HasRole
		r := wr.ToDS()
		hr = &r
	}
	filters := datastore.UserSearchFilters{
		Username:      req.Filters.Username,
		UserID:        req.Filters.UserID,
		HasPunishment: hp,
		SharesIPWith:  req.Filters.SharesIPWith,
		HasRole:       hr,
	}
	sort := datastore.UserSearchSort{
		By:        req.Sort.By.ToDS(),
		Direction: req.Sort.Order.ToDS(),
	}

	// Make query
	users, err := h.ds.SearchUsers(filters, sort, req.Page.Offset, req.Page.PerPage)
	if err != nil {
		return
	}

	// Convert
	var results []userDetail
	for _, user := range users {
		var punish *punishmentDetail
		if user.CurrentPunishment != nil {
			p := *user.CurrentPunishment
			wpt := webtypes.WPunishmentType(p.PunishmentType)

			punish = &punishmentDetail{
				StartedAt: p.CreatedAt,
				Type:      wpt,
				ExpiresAt: p.ExpiresAt,
				Reason:    p.Reason,
			}
		}

		wrole := webtypes.WRole(user.Role)
		result := userDetail{
			ID:                user.ID,
			CreatedAt:         user.CreatedAt,
			Username:          user.Username,
			LastVisitAt:       user.LastVisitAt,
			LastSeenIP:        user.LastSeenIP,
			ModNote:           user.ModNote,
			CurrentPunishment: punish,
			Role:              wrole,
		}

		results = append(results, result)
	}

	// Return it
	web.SendResOK(w, results)

	return
}

// Creates a punishment object, then applies it to a user.
// If "enforce by IP" is enabled, applies it to the user, their IP,
// and any other accounts on their IP.
func (h *Handlers) HandlePunish(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	type punishReq struct {
		UserID    uuid.UUID `validate:"required"`
		Type      webtypes.PunishmentType
		Reason    string
		ExpiresAt *time.Time

		EnforceByIP bool
	}
	type punishRes struct {
		ID           uuid.UUID
		CreatedAt    time.Time
		Type         webtypes.PunishmentType
		IsIPEnforced bool
		ExpiresAt    *time.Time
		Reason       string
	}

	// Parse request
	req, err := web.ParseBody[punishReq](r)
	if err != nil {
		return
	}

	// Take out some values we will be using
	ptype := req.Type.ToDS()
	enforceByIP := req.EnforceByIP

	// Values resulting from tx
	var fPunish *datastore.Punishment

	// Core logic involves many steps, so run in a tx
	err = h.ds.WithTx(func(dtx *datastore.DataStoreTx) error {
		// Find out who we will be applying the punishment to
		var targets []*datastore.User
		if enforceByIP {
			// It is just one user
			target, err := dtx.GetUserByID(req.UserID)
			if err != nil {
				return err
			}
			// Make sure the user exists
			if target == nil {
				// That user wasn't found
				return web.ErrNoSuchUser
			}
			targets = []*datastore.User{target}
		} else {
			// It is at least one user,
			// as well as anybody they currently share an IP with
			targets_, err := dtx.GetUsersSharingIPOf(req.UserID)
			if err != nil {
				return err
			}
			// Make sure we found any users
			if len(targets_) == 0 {
				// There are no users found
				// That also means the user specified in the request
				// does not exist
				return web.ErrNoSuchUser
			}
			targets = targets_
		}

		// Make sure the moderator is allowed to apply
		// the punishment to these users
		for _, target := range targets {
			if !session.ForUser.CanApplyPunishmentOfTypeToUser(target, ptype) {
				// TODO: add details
				return web.ErrMayNotPunishUser
			}
		}

		// Create punishment object in DB
		punish, err := dtx.CreatePunishment(ptype, enforceByIP, req.ExpiresAt, req.Reason)
		if err != nil {
			return err
		}

		// If we are enforcing by IP, set the current punishment
		// for the targetted users' IP
		if enforceByIP {
			// We already know we have at least one user
			// who has a valid IP, so sample it from them
			ip := *targets[0].LastSeenIP

			// Set punishment
			if err := dtx.SetIPPunishment(ip, punish.ID); err != nil {
				return err
			}
		}

		// Set the current punishment for all affected users
		// TODO(batch): This could be batched but it shouldn't matter
		// unless a user has a very large number of alt accounts
		for _, target := range targets {
			if err := dtx.SetUserPunishment(target.ID, punish.ID); err != nil {
				return err
			}
		}

		// TODO: add audit log entry
		// (muted/banned X permanently/for x minutes)
		// (ip banned X, affecting []X users...)

		// Yield resulting values
		fPunish = punish

		return nil
	})
	if err != nil {
		return
	}

	// TODO: disconnect all affected users
	// (or live-update their punishments)

	// Return the punishment so it can be shown
	// inside the moderation panel
	wpt := webtypes.WPunishmentType(fPunish.PunishmentType)
	web.SendResOK(w, punishRes{
		ID:           fPunish.ID,
		CreatedAt:    fPunish.CreatedAt,
		Type:         wpt,
		IsIPEnforced: fPunish.IsIPEnforced,
		ExpiresAt:    fPunish.ExpiresAt,
		Reason:       fPunish.Reason,
	})

	return
}

// Allow edits to some details of a punishment.
// It is expected that both fields will be specified,
// even if they are the same values.
func (h *Handlers) HandleAdjustPunishment(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	type adjustPunishmentReq struct {
		PunishmentID uuid.UUID `validate:"required"`
		Reason       string
		ExpiresAt    *time.Time
	}
	type adjustPunishmentRes struct {
		Success bool
	}

	// Parse request
	req, err := web.ParseBody[adjustPunishmentReq](r)
	if err != nil {
		return
	}

	// Make adjustments..
	err = h.ds.AdjustPunishment(req.PunishmentID, req.Reason, req.ExpiresAt)
	if err == datastore.ErrNotFound {
		err = web.ErrNoSuchPunishment
		return
	}
	if err != nil {
		return
	}

	// Send response OK
	web.SendResOK(w, adjustPunishmentRes{
		Success: true,
	})

	return
}

// Remove the user from their current punishment. (& any other affected users/IPs)
func (h *Handlers) HandlePardon(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	type pardonReq struct {
		UserID uuid.UUID `validate:"required"`
	}
	type pardonRes struct {
		Success bool
	}

	// Parse request
	req, err := web.ParseBody[pardonReq](r)
	if err != nil {
		return
	}

	// Work in a transaction
	// We have multiple steps where app-layer error can occur
	err = h.ds.WithTx(func(dtx *datastore.DataStoreTx) error {
		// First try to get the specified user
		user, err := dtx.GetUserByID(req.UserID)
		if err != nil {
			return err
		}
		if user == nil {
			// We should not be getting passed invalid users
			return web.ErrNoSuchUser
		}

		// If they don't have a punishment we can't fulfill the request
		if user.CurrentPunishment == nil {
			return web.ErrUserHasNoPunishment
		}

		// Now end all user punishment relations involving their punishment
		// TODO(batch)
		punish := user.CurrentPunishment
		if err := dtx.EndUserRelationsForPunishment(punish.ID); err != nil {
			return err
		}

		// And, the same for IP (optionally)
		// TODO(batch)
		if punish.IsIPEnforced {
			if err := dtx.EndIPRelationsForPunishment(punish.ID); err != nil {
				return err
			}
		}

		// It seems like everything went ok
		return nil
	})
	if err != nil {
		return
	}

	// Send OK
	web.SendResOK(w, pardonRes{
		Success: true,
	})

	return
}

func (h *Handlers) HandleHiAdmin(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	w.Write([]byte("hi admin"))
	return
}

func (h *Handlers) HandleHiModerator(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	w.Write([]byte("hi moderator"))
	return
}
