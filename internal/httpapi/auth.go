package httpapi

import "github.com/ForbiddenR/snotes/internal/auth"

type authenticator interface {
	Login(username, credential string) (auth.Token, error)
	VerifyToken(raw string) error
}
