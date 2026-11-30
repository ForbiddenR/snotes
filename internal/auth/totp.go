package auth

import (
	"encoding/base32"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

const (
	totpPeriod     = 30
	totpCodeLength = int(otp.DigitsSix)
)

type totpState struct {
	secret   string
	mu       sync.Mutex
	lastStep int64
}

func newTOTPState(key string) *totpState {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).
		EncodeToString([]byte(key))
	return &totpState{secret: secret}
}

func (t *totpState) verifyAndUse(code string, now time.Time) bool {
	if len(code) != totpCodeLength {
		return false
	}
	valid, err := totp.ValidateCustom(code, t.secret, now, totp.ValidateOpts{
		Period:    totpPeriod,
		Skew:      0,
		Digits:    otp.DigitsSix,
		Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil || !valid {
		return false
	}

	step := now.Unix() / totpPeriod
	t.mu.Lock()
	defer t.mu.Unlock()

	if step <= t.lastStep {
		return false
	}
	t.lastStep = step
	return true
}

func (t *totpState) enrollmentURI(username string) (string, error) {
	const issuer = "snotes"
	account := strings.ToLower(username)
	if account == "" || strings.ContainsRune(account, ':') {
		return "", errors.New("TOTP account must be non-empty and contain no colon")
	}

	u := url.URL{
		Scheme:  "optauth",
		Host:    "totp",
		Path:    "/" + issuer + ":" + account,
		RawPath: "/" + url.PathEscape(issuer) + ":" + url.PathEscape(account),
	}
	u.RawQuery = url.Values{
		"secret":    {t.secret},
		"issuer":    {issuer},
		"algorithm": {"SHA1"},
		"digits":    {"6"},
		"period":    {strconv.Itoa(totpPeriod)},
	}.Encode()

	return u.String(), nil
}

func (s *Service) EnrollmentURI() (string, error) {
	if s.totp == nil {
		return "", errors.New("TOTP is not enabled")
	}

	return s.totp.enrollmentURI(s.cfg.Username)
}
