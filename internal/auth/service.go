package auth

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"time"
)

var ErrInvalidCredentials = errors.New("invalid login credntials")

type Config struct {
	Mode       string
	Username   string
	Password   string
	TOTPKey    string
	SigningKey []byte
	TokenTTL   time.Duration
}

type Service struct {
	cfg            Config
	passwordDigest [sha256.Size]byte
	totp           *totpState
}

func New(cfg Config) (*Service, error) {
	switch cfg.Mode {
	case "password", "totp":
	default:
		return nil, errors.New("auth mode must be password or totp")
	}

	cfg.Username = strings.ToLower(cfg.Username)
	if cfg.Username == "" || cfg.Password == "" {
		return nil, errors.New("username and password are required")
	}
	if len(cfg.SigningKey) == 0 {
		return nil, errors.New("JWT signing key is required")
	}
	if cfg.TokenTTL <= 0 {
		return nil, errors.New("token TTL must be postive")
	}
	s := &Service{
		passwordDigest: sha256.Sum256([]byte(cfg.Password)),
	}
	if cfg.Mode == "totp" {
		if cfg.TOTPKey == "" {
			return nil, errors.New("TOTP key is required in totp mode")
		}
		s.totp = newTOTPState(cfg.TOTPKey)

	}
	cfg.SigningKey = bytes.Clone(cfg.SigningKey)
	cfg.Password = ""
	cfg.TOTPKey = ""
	s.cfg = cfg

	return s, nil
}

func (s Service) Login(username, credential string) (Token, error) {
	password := credential
	var code string

	if s.totp != nil {
		if len(credential) <= totpCodeLength {
			return Token{}, ErrInvalidCredentials
		}
		split := len(credential) - totpCodeLength
		password = credential[:split]
		code = credential[split:]
	}

	digest := sha256.Sum256([]byte(password))
	passwordOk := subtle.ConstantTimeCompare(digest[:], s.passwordDigest[:]) == 1
	if strings.ToLower(username) != s.cfg.Username || !passwordOk {
		return Token{}, ErrInvalidCredentials
	}

	now := time.Now()
	if s.totp != nil && !s.totp.verifyAndUse(code, now) {
		return Token{}, ErrInvalidCredentials
	}
	return s.issueToken(now)
}
