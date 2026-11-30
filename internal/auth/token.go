package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var ErrInvalidToken = errors.New("invalid or expired token")

type Token struct {
	AccessToken string
}

func (s *Service) issueToken(now time.Time) (Token, error) {
	claims := jwt.RegisteredClaims{
		Subject:   s.cfg.Username,
		ExpiresAt: jwt.NewNumericDate(now.Add(s.cfg.TokenTTL)),
	}

	raw, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).
		SignedString(s.cfg.SigningKey)
	if err != nil {
		return Token{}, err
	}

	return Token{AccessToken: raw}, nil
}

func (s *Service) VerifyToken(raw string) error {
	token, err := jwt.ParseWithClaims(
		raw,
		&jwt.RegisteredClaims{},
		func(_ *jwt.Token) (any, error) {
			return s.cfg.SigningKey, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithSubject(s.cfg.Username),
	)
	if err != nil || !token.Valid {
		return ErrInvalidToken
	}

	return nil
}
