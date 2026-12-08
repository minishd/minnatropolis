package web

import (
	"fmt"
)

// Strongly-typed representation of an API error.
//
// Its contents are used to format an HTTP response
// to be read by the frontend
type Error struct {
	Status int
	Note   string
}

func (we *Error) Error() string {
	return fmt.Sprintf("web error %d (%s)", we.Status, we.Note)
}

// Pre-defined errors that may be raised by
// an API endpoint handler.
//
// (Please define any new errors here as well..)
var (
	ErrInvalidCredentials = &Error{400, "invalid credentials"}
	ErrUsernameTaken      = &Error{400, "username taken"}
	ErrUsernameInvalid    = &Error{400, "username invalid"}
	ErrUsernameFiltered   = &Error{400, "username filtered"}

	ErrNoSuchUser      = &Error{404, "no such user"}
	ErrAlreadyBlocked  = &Error{400, "user is already blocked"}
	ErrNotBlocked      = &Error{400, "user was not blocked"}
	ErrCannotBlockSelf = &Error{400, "cannot block self"}

	ErrNoSuchParty      = &Error{404, "no such party"}
	ErrAlreadyInParty   = &Error{400, "already in a party"}
	ErrNotInParty       = &Error{400, "not in a party"}
	ErrPartyNameInvalid = &Error{400, "party name invalid"}

	ErrNotInMap = &Error{400, "not in a map"}

	ErrNoBanned     = &Error{403, "banned account is disallowed"}
	ErrNoPermission = &Error{403, "missing permission"}
	ErrNoRegister   = &Error{403, "registration is disallowed"}

	// Maybe fold into [ErrNoPermission]
	ErrMayNotPunishUser    = &Error{403, "may not punish user"}
	ErrUserHasNoPunishment = &Error{400, "user has no punishment"}
	ErrNoSuchPunishment    = &Error{400, "no such punishment"}

	ErrUnauthorized    = &Error{401, "unauthorized"}
	ErrTooManyRequests = &Error{429, "too many requests"}
	ErrNotJSON         = &Error{415, "only json accepted"}
	ErrQueryMalformed  = &Error{400, "request query malformed"}
	ErrBodyMalformed   = &Error{400, "request body malformed"}
	ErrRequestInvalid  = &Error{400, "request fails validation"}
	ErrServerInternal  = &Error{500, "internal server error"}
)
