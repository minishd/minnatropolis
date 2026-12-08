package auth

import (
	"crypto/rand"
	"net/http"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/google/uuid"
	"github.com/minishd/minnatropolis/api/web"
	"github.com/minishd/minnatropolis/datastore"
	"github.com/minishd/minnatropolis/textfilter"
)

// Shared state for /auth API endpoint handlers
type Handlers struct {
	ds          *datastore.DataStore
	tfUsernames *textfilter.TextFilter
}

func NewHandlers(ds *datastore.DataStore, tfUsernames *textfilter.TextFilter) *Handlers {
	return &Handlers{ds, tfUsernames}
}

const sessionTokenLifetime = time.Hour * 24 * 30

func sessionTokenExpiryNow() time.Time {
	return time.Now().Add(sessionTokenLifetime)
}

type authRes struct {
	Success bool
}

// Helper for repeated set-cookie, send-OK pattern
func sendCookieOK(w http.ResponseWriter, token string) {
	web.SetAuthCookie(w, token)
	web.SendResOK(w, authRes{true})
}

// Helper function that generates a session token for a user
// and returns its string value
func issueSessionToken(dtx *datastore.DataStoreTx, forUser uuid.UUID) (token string, err error) {
	// Generate token string
	// then try to add it to DB
	token = rand.Text()
	expiresAt := sessionTokenExpiryNow()
	err = dtx.CreateSessionToken(forUser, token, expiresAt)
	if err != nil {
		return
	}

	// Successful
	return
}

// Handles account registration
func (h *Handlers) HandleRegister(w http.ResponseWriter, r *http.Request) (err error) {
	type registerReq struct {
		// Further validation of username is implemented
		// as a DB constraint
		Username string `validate:"required"`
		Password string `validate:"required,min=8,max=128"`
	}

	// Values yielded
	var token string

	// Begin tx
	err = h.ds.WithTx(func(dtx *datastore.DataStoreTx) (err error) {
		// Look up punishment for this IP
		ip := web.GetIP(r)
		punishment, err := dtx.GetActivePunishmentForIP(ip)
		if err != nil {
			return
		}

		// If they're not allowed to register an account
		// don't let them
		if punishment != nil && punishment.DoesBlockRegistration() {
			err = web.ErrNoRegister
			return
		}

		// Parse request
		req, err := web.ParseBody[registerReq](r)
		if err != nil {
			return
		}

		// Test username on text filter
		if h.tfUsernames.ContainsAny(req.Username) {
			err = web.ErrUsernameFiltered
			return
		}

		// Hash password
		pwHash, err := argon2id.CreateHash(req.Password, argon2id.DefaultParams)
		if err != nil {
			return
		}

		// Try to create in DB
		user, err := dtx.CreateUser(req.Username, pwHash, datastore.PwHashArgon2id)
		if err == datastore.ErrNotUnique {
			err = web.ErrUsernameTaken
			return
		}
		if err == datastore.ErrFailsCheck {
			err = web.ErrUsernameInvalid
			return
		}
		if err != nil {
			return
		}

		// Apply punishment if we found one
		if punishment != nil {
			err = dtx.SetUserPunishment(user.ID, punishment.ID)
			if err != nil {
				return
			}
		}

		// Return a session token
		// for the new account
		token, err = issueSessionToken(dtx, user.ID)
		if err != nil {
			return
		}

		// We are done with the tx
		return
	})
	if err != nil {
		return
	}

	web.SetAuthCookie(w, token)
	web.SendResOK(w, authRes{true})
	return
}

// Handles logging into accounts
func (h *Handlers) HandleLogin(w http.ResponseWriter, r *http.Request) (err error) {
	type loginReq struct {
		Username string `validate:"required"`
		Password string `validate:"required"`
	}

	// Parse request
	req, err := web.ParseBody[loginReq](r)
	if err != nil {
		return
	}

	// Values yielded
	var token string

	// Begin tx
	err = h.ds.WithTx(func(dtx *datastore.DataStoreTx) (err error) {
		// Look up user in database
		user, err := dtx.GetUserByUsername(req.Username)
		if err != nil {
			return
		}
		if user == nil {
			err = web.ErrInvalidCredentials
			return
		}

		// Check if password matches
		match, err := argon2id.ComparePasswordAndHash(req.Password, user.PwHash)
		if err != nil {
			return
		}
		if !match {
			err = web.ErrInvalidCredentials
			return
		}

		// It does match so give them a session token
		token, err = issueSessionToken(dtx, user.ID)
		if err != nil {
			return
		}

		// We are done in tx
		return
	})
	if err != nil {
		return
	}

	// Send back token issued
	sendCookieOK(w, token)
	return
}

// Handles logging out of accounts
// (Needs authentication)
func (h *Handlers) HandleLogout(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	err = h.ds.DeleteSessionToken(session.ID)
	if err != nil {
		return
	}

	sendCookieOK(w, "")
	return
}

// Signs out all other sessions besides the current
func (h *Handlers) HandleLogoutOthers(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	err = h.ds.ClearOtherSessionTokensForUser(session.ForUser.ID, session.ID)
	if err != nil {
		return
	}

	// TODO: disconnect relevant sessions from game

	web.SendResOK(w, authRes{true})
	return
}

// Renews the current session token
func (h *Handlers) HandleRenew(w http.ResponseWriter, r *http.Request, session *datastore.SessionToken) (err error) {
	expiresAt := sessionTokenExpiryNow()
	err = h.ds.UpdateSessionTokenExpiry(session.ID, expiresAt)
	if err != nil {
		return
	}

	// set cookie again so it won't expire
	sendCookieOK(w, session.Token)
	return
}
