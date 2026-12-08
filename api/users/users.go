package users

import (
	"net/http"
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

func (h *Handlers) HandleMe(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	type punishmentInfo struct {
		StartedAt time.Time
		EndsAt    *time.Time
		Type      webtypes.PunishmentType
		Reason    string
	}
	type meRes struct {
		AccountID  uuid.UUID
		Username   string
		CreatedAt  time.Time
		Punishment *punishmentInfo
	}

	var punishInfo *punishmentInfo
	if punish := session.ForUser.CurrentPunishment; punish != nil && !punish.IsHiddenToUser() {
		wpt := webtypes.WPunishmentType(punish.PunishmentType)
		punishInfo = &punishmentInfo{
			StartedAt: punish.CreatedAt,
			EndsAt:    punish.ExpiresAt,
			Type:      wpt,
			Reason:    punish.Reason,
		}
	}

	web.SendResOK(w, meRes{
		AccountID:  session.ForUser.ID,
		Username:   session.ForUser.Username,
		CreatedAt:  session.ForUser.CreatedAt,
		Punishment: punishInfo,
	})
	return
}

type blocklistEntry struct {
	ID       uuid.UUID
	Username string
}
type blocklistRes struct {
	Blocked []blocklistEntry
}

func usersToBlockList(users []*datastore.User) []blocklistEntry {
	blocked := []blocklistEntry{}
	for _, user := range users {
		blocked = append(blocked, blocklistEntry{
			ID:       user.ID,
			Username: user.Username,
		})
	}
	return blocked
}

// Returns all accounts the user has blocked
// (Needs authentication)
func (h *Handlers) HandleBlockList(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	// Look up user's block list
	users, err := h.ds.GetBlockedUsers(session.ForUser.ID)
	if err != nil {
		return
	}

	// Convert to blocklist entries, return..
	blocked := usersToBlockList(users)
	web.SendResOK(w, blocklistRes{blocked})
	return
}

// Adds an account to user's block list
// (Needs authentication)
func (h *Handlers) HandleBlockListAdd(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	type blocklistAddReq struct {
		UserID uuid.UUID
	}
	type blocklistAddRes = blocklistRes

	// Parse request
	req, err := web.ParseBody[blocklistAddReq](r)
	if err != nil {
		return
	}

	// If it is the same as logged in user,
	// reject request
	if req.UserID == session.ForUser.ID {
		err = web.ErrCannotBlockSelf
		return
	}

	// Try to add blocked user
	users, err := h.ds.AddBlockRelation(session.ForUser.ID, req.UserID)
	switch err {
	case datastore.ErrNotUnique:
		err = web.ErrAlreadyBlocked
	case datastore.ErrUnknownFkey:
		err = web.ErrNoSuchUser
	}
	if err != nil {
		return
	}

	// Update multiplayer
	h.rh.UpdateBlockList(session.ForUser.ID, users)
	h.ch.UpdateBlockList(session.ForUser.ID, users)

	// No error, they should be blocked now
	blocked := usersToBlockList(users)
	web.SendResOK(w, blocklistAddRes{blocked})
	return
}

// Removes an account from user's block list
// (Needs authentication)
func (h *Handlers) HandleBlockListRemove(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	type blocklistRemoveReq struct {
		UserID uuid.UUID
	}
	type blocklistRemoveRes = blocklistRes

	// Parse request
	req, err := web.ParseBody[blocklistRemoveReq](r)
	if err != nil {
		return
	}

	// Try to remove blocked user
	users, err := h.ds.RemoveBlockRelation(session.ForUser.ID, req.UserID)
	if err == datastore.ErrNotFound {
		err = web.ErrNotBlocked
		return
	}
	if err != nil {
		return
	}

	// Update multiplayer
	h.rh.UpdateBlockList(session.ForUser.ID, users)
	h.ch.UpdateBlockList(session.ForUser.ID, users)

	// No error, so they should be unblocked now
	blocked := usersToBlockList(users)
	web.SendResOK(w, blocklistRemoveRes{blocked})
	return
}
