package chat

// Figuring out who gets a chat message

import (
	"encoding/json"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/minishd/minnatropolis/api/web"
	"github.com/minishd/minnatropolis/datastore"
)

func (h *Handler) processMessage(u *User, channel Channel, content string) {
	d := u.getData()

	// Make sure we only process messages from logged-in user
	acc := d.account
	if acc == nil {
		u.SendError(web.ErrUnauthorized)
		return
	}

	// Filter message's text
	content = h.tf.ReplaceAll(content, "♥", true)

	// Figure out who should get it
	var shouldGet func(them *clientData) bool
	if acc.punishment == nil {
		// No punishment, handle normally..

		switch channel {

		case ChannelGlobal:
			shouldGet = func(them *clientData) bool { return true }

		case ChannelMap:
			roommates, ok := h.rh.GetRoommates(d.cuuid)
			if !ok {
				// Not in-game
				u.SendError(web.ErrNotInMap)
				return
			}
			shouldGet = func(them *clientData) bool {
				_, ok := roommates[them.cuuid]
				return ok
			}

		case ChannelParty:
			partyID, ok := acc.getParty()
			if !ok {
				u.SendError(web.ErrNotInParty)
				return
			}
			shouldGet = func(them *clientData) bool {
				themA := them.account
				if themA == nil {
					log.Println("bug: logged-out user received a party message", d.cuuid, them.cuuid)
					return false
				}
				theirPartyID, ok := themA.getParty()
				return ok && theirPartyID == partyID
			}

		default:
			// If we validated a channel,
			// we should also be handling it
			panic("unhandled chat channel")

		}
	} else {
		// There is a punishment, handle accordingly

		switch acc.punishment.PunishmentType {
		// For regular mutes and bans, nobody gets it
		case datastore.PunishmentMute, datastore.PunishmentBan:
			log.Println("a muted user spoke", acc.uuid)
			shouldGet = func(_ *clientData) bool { return false }

		// For silent ban, user gets their own message
		case datastore.PunishmentBanSilent:
			shouldGet = func(them *clientData) bool { return them.cuuid == d.cuuid }

		default:
			panic("unhandled punishment type")
		}
	}

	h.broadcast(d, shouldGet, messageS2C{
		Type:     typeMessage,
		ID:       uuid.Must(uuid.NewV7()),
		Channel:  channel,
		AuthorID: acc.uuid,
		Author:   acc.name,
		Content:  content,
		SentAt:   time.Now(),
	})
}

// Send to everyone who should get it, skipping blocked users
func (h *Handler) broadcast(from *clientData, shouldGet func(them *clientData) bool, msg any) {
	data, err := json.Marshal(msg)
	if err != nil {
		panic(err)
	}

	h.usersMu.RLock()
	defer h.usersMu.RUnlock()
	for u := range h.users {
		them := u.getData()
		if !shouldGet(them) || isBlockedBetween(from, them) {
			continue
		}
		u.sendRaw(data)
	}
}
