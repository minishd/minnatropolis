package web

import (
	"log"
	"net/http"
	"net/netip"

	"github.com/minishd/minnatropolis/datastore"
)

const kSession = "session"

func setCookie(w http.ResponseWriter, key, value string, maxAge int) {
	cookie := &http.Cookie{
		Name:        key,
		Value:       value,
		MaxAge:      maxAge,
		SameSite:    http.SameSiteStrictMode,
		HttpOnly:    true,
		Secure:      true,
		Partitioned: true,
		Path:        "/",
	}
	http.SetCookie(w, cookie)
}

func SetAuthCookie(w http.ResponseWriter, token string) {
	var maxAge int
	if token != "" {
		maxAge = 3600 * 24 * 7
	} else {
		// we are clearing the cookie,
		// so set max age to 0 as well
		maxAge = 0
	}

	setCookie(w, kSession, token, maxAge)
}

// Reads the IP of a request
func GetIP(r *http.Request) netip.Addr {
	// First, try x-forwarded-for header
	xff := r.Header.Get("x-forwarded-for")
	if xff != "" {
		addr, err := netip.ParseAddr(xff)
		if err == nil {
			return addr
		}
	}

	// If that doesn't work, use connection IP
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		log.Println("couldn't read IP from request", err)
		return netip.IPv4Unspecified()
	}

	// That worked, return the connection IP
	return ap.Addr()
}

// Reads and looks up a provided session token
func GetAuth(ds *datastore.DataStore, r *http.Request) (st *datastore.SessionToken, err error) {
	// Read token from cookie
	cookie, err_ := r.Cookie(kSession)
	if err_ != nil {
		// [http.Request.Cookie] only returns an error
		// if the cookie was not found.
		// (We do not consider that an error)
		return
	}
	token := cookie.Value

	// Skip if it's obviously not valid
	if token == "" {
		return
	}

	// Look up token
	st, err = ds.LookupSessionToken(token)
	if err != nil {
		return
	}

	return
}
