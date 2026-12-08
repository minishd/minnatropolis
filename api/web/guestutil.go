package web

import (
	"net/http"

	"github.com/google/uuid"
)

var (
	nsProject = uuid.NewSHA1(uuid.NameSpaceURL, []byte("unconscious.online"))
	nsGuest   = uuid.NewSHA1(nsProject, []byte("guestuuid"))
)

const kGuest = "guest"

func deriveUUID(guest string) uuid.UUID {
	return uuid.NewSHA1(nsGuest, []byte(guest))
}

func GetGuestUUID(r *http.Request) (cuuid uuid.UUID, err error) {
	// Read cookie from request
	cookie, err := r.Cookie(kGuest)
	if err != nil {
		return
	}
	guest := cookie.Value

	// Derive UUID
	cuuid = deriveUUID(guest)
	return
}
