package chat

// Event handlers for chat websocket

import (
	"log"
	"net/http"
	"strings"
	"sync"
	"unicode"

	"github.com/google/uuid"
	"github.com/lxzan/gws"
	"github.com/minishd/minnatropolis/api/room"
	"github.com/minishd/minnatropolis/api/web"
	"github.com/minishd/minnatropolis/datastore"
	"github.com/minishd/minnatropolis/textfilter"
	"golang.org/x/time/rate"
)

// Shared handler for chat websocket events
// Implements [gws.Event]
type Handler struct {
	ds *datastore.DataStore
	rh *room.Handler // for map chat
	tf *textfilter.TextFilter

	// Keyed by connection because one account can have multiple tabs open
	users   map[*User]struct{}
	usersMu sync.RWMutex
}

func NewHandler(ds *datastore.DataStore, rh *room.Handler, tf *textfilter.TextFilter) *Handler {
	return &Handler{
		ds: ds,
		rh: rh,
		tf: tf,

		users: make(map[*User]struct{}),
	}
}

func (h *Handler) Authorize(r *http.Request, session gws.SessionStorage) bool {
	// Look up token
	st, err := web.GetAuth(h.ds, r)
	if err != nil {
		log.Println("session token lookup failed:", err)
		return false
	}

	// Prepare struct, we will saturate it
	// if the user is logged in
	var account *accountData
	var cuuid uuid.UUID

	if st != nil {
		// User is logged in....
		// Look up their blocklist
		blockedUsers, err := h.ds.GetBlockedUsers(st.ForUser.ID)
		if err != nil {
			log.Println("blocklist lookup failed:", err)
			return false
		}
		blocklist := make(map[uuid.UUID]struct{}, len(blockedUsers))
		for _, user := range blockedUsers {
			blocklist[user.ID] = struct{}{}
		}

		// Look up their current party
		party, err := h.ds.GetUserParty(st.ForUser.ID)
		if err != nil {
			log.Println("party lookup failed:", err)
			return false
		}
		var partyID *uuid.UUID
		if party != nil {
			partyID = &party.ID
		}

		// Set CUUID
		cuuid = st.ForUser.ID

		account = &accountData{
			uuid:       st.ForUser.ID,
			name:       st.ForUser.Username,
			punishment: st.ForUser.CurrentPunishment,
			blocklist:  blocklist,
			partyID:    partyID,
		}
	} else {
		// We are not logged in
		// So just derive CUUID
		cuuid_, err := web.GetGuestUUID(r)
		if err != nil {
			// Your chat is not going to work....
			return false
		}
		cuuid = cuuid_
	}

	// Set up data
	session.Store(kClientData, &clientData{
		cuuid:   cuuid,
		account: account,
		limiter: rate.NewLimiter(rate.Every(sendRateLimitEvery), sendRateLimitBurst),
	})

	// Authorize connection
	return true
}

func (h *Handler) OnOpen(c *gws.Conn) {
	u := NewUser(c)

	// Add to user registry
	h.usersMu.Lock()
	h.users[u] = struct{}{}
	h.usersMu.Unlock()
}

func (h *Handler) OnMessage(c *gws.Conn, msg *gws.Message) {
	defer msg.Close()

	u := NewUser(c)
	d := u.getData()

	if msg.Opcode != gws.OpcodeText {
		return
	}

	// Don't let them spam
	if !d.limiter.Allow() {
		u.SendError(web.ErrTooManyRequests)
		return
	}

	// Parse & validate message
	req, err := web.ParseJSON[sendMessageC2S](msg)
	if err != nil {
		u.SendError(err)
		return
	}

	// No empty messages or control characters
	content := strings.TrimSpace(req.Content)
	if content == "" || strings.ContainsFunc(content, unicode.IsControl) {
		u.SendError(web.ErrRequestInvalid)
		return
	}

	h.processMessage(u, req.Channel, content)
}

func (h *Handler) OnClose(c *gws.Conn, err error) {
	u := NewUser(c)

	// Remove from user registry
	h.usersMu.Lock()
	delete(h.users, u)
	h.usersMu.Unlock()
}

func (h *Handler) OnPing(c *gws.Conn, payload []byte) {
	_ = c.WritePong(payload)
}
func (h *Handler) OnPong(c *gws.Conn, payload []byte) {}
