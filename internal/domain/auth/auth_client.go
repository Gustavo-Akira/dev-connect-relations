package auth

import "errors"

// ErrUnauthorized means the identity service refused the supplied credentials.
var ErrUnauthorized = errors.New("unauthorized")

type AuthClient interface {
	GetProfile(token string) (*int64, error)
}
