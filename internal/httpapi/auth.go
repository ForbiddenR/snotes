package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/ForbiddenR/snotes/internal/auth"
)

type authenticator interface {
	Login(username, credential string) (auth.Token, error)
	VerifyToken(raw string) error
}

type loginRequest struct {
	Username *string `json:"username"`
	Password *string `json:"password"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	var input loginRequest
	if !readJSON(w, r, &input) {
		return
	}
	if input.Username == nil || input.Password == nil {
		writeError(w, http.StatusUnprocessableEntity, "Username and password are required.")
		return
	}

	token, err := s.auth.Login(*input.Username, *input.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeError(w, http.StatusUnauthorized, "Invalid login details.")
		return
	}
	if err != nil {
		writeInternalError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, tokenResponse{
		AccessToken: token.AccessToken,
		TokenType:   "bearer",
	})
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	if s.auth == nil {
		return next
	}

	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		token := requestToken(r)
		if token == "" || s.auth.VerifyToken(token) != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "Invalid authentication credentials")
			return
		}

		next(w, r)
	}
}

func requestToken(r *http.Request) string {
	scheme, value, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if strings.EqualFold(scheme, "Bearer") {
		return strings.TrimSpace(value)
	}

	cookie, err := r.Cookie("token")
	if err != nil {
		return ""
	}

	return cookie.Value
}
