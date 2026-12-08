package chat

// Functions meant to be called by HTTP API
// can go here

import (
	"github.com/google/uuid"
	"github.com/minishd/minnatropolis/datastore"
)

// Run f on each of an account's chat connections
func (h *Handler) forEachConnOf(accountUUID uuid.UUID, f func(acc *accountData)) {
	h.usersMu.RLock()
	defer h.usersMu.RUnlock()

	for u := range h.users {
		d := u.getData()
		acc := d.account
		if acc == nil {
			continue
		}
		if acc.uuid == accountUUID {
			f(acc)
		}
	}
}

// Update a user's blocklist
func (h *Handler) UpdateBlockList(accountUUID uuid.UUID, blocked []*datastore.User) {
	// Make new blocklist
	blocklistNew := make(map[uuid.UUID]struct{}, len(blocked))
	for _, them := range blocked {
		blocklistNew[them.ID] = struct{}{}
	}

	h.forEachConnOf(accountUUID, func(acc *accountData) {
		acc.mu.Lock()
		acc.blocklist = blocklistNew
		acc.mu.Unlock()
	})
}

// Update a user's party. nil if they left
func (h *Handler) UpdateParty(accountUUID uuid.UUID, partyID *uuid.UUID) {
	h.forEachConnOf(accountUUID, func(acc *accountData) {
		acc.mu.Lock()
		acc.partyID = partyID
		acc.mu.Unlock()
	})
}
