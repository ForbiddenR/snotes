package httpapi

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"time"
)

type Config struct {
	AuthType         string `json:"authType"`
	PathPrefix       string `json:"-"`
	QuickAccessHide  bool   `json:"quickAccessHide"`
	QuickAccessTitle string `json:"quickAccessTitle"`
	QuickAccessTerm  string `json:"quickAccessTerm"`
	QuickAccessSort  string `json:"quickAccessSort"`
	QuickAccessLimit int    `json:"quickAccessLimit"`
}

type Server struct {
	cfg         Config
	auth        authenticator
	notes       noteStore
	attachments attachmentStore
	search      searchIndex
	handler     http.Handler
}

var (
	pathPrefixPattern = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)+$`)
	baseTagPattern    = regexp.MustCompile(`(?i)<base(?:\s[^>]*)?>`)
)

func New(
	cfg Config,
	dist fs.FS,
	auth authenticator,
	notes noteStore,
	attachments attachmentStore,
	search searchIndex,
) (*Server, error) {
	switch cfg.AuthType {
	case "password", "totp":
		if auth == nil {
			return nil, errors.New("authentication service is required")
		}
	case "none", "read_only":
		if auth != nil {
			return nil, errors.New("public mode must not have an authentication service")
		}
	default:
		return nil, fmt.Errorf("unsupported auth type %q", cfg.AuthType)
	}

	if cfg.PathPrefix != "" &&
		(!pathPrefixPattern.MatchString(cfg.PathPrefix) || path.Clean(cfg.PathPrefix) != cfg.PathPrefix) {
		return nil, fmt.Errorf("invalid path prefix: %q", cfg.PathPrefix)
	}

	if notes == nil || attachments == nil || search == nil {
		return nil, errors.New("note store, attachment store and search index are required")
	}

	s := &Server{
		cfg:         cfg,
		auth:        auth,
		notes:       notes,
		attachments: attachments,
		search:      search,
	}

	mux := http.NewServeMux()
	s.registerAPIRoutes(mux)

	if dist != nil {
		if err := registerFrontend(mux, dist, cfg.PathPrefix); err != nil {
			return nil, err
		}
	}

	s.handler = mux
	if cfg.PathPrefix != "" {
		prefixed := http.NewServeMux()
		prefixed.Handle(cfg.PathPrefix+"/", http.StripPrefix(cfg.PathPrefix, mux))
		s.handler = prefixed
	}

	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) registerAPIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", writeOK)
	mux.HandleFunc("GET /api/config", s.getConfig)
	mux.HandleFunc("GET /api/auth-check", s.requireAuth(writeOK))

	if s.auth != nil {
		mux.HandleFunc("POST /api/token", s.login)
	}

	mux.HandleFunc("GET /api/notes/{title}", s.requireAuth(s.getNode))
	mux.HandleFunc("GET /api/search", s.requireAuth(s.searchNotes))
	mux.HandleFunc("GET /api/tags", s.requireAuth(s.listTags))

	mux.HandleFunc("GET /api/attachments/{filename}", s.requireAuth(s.getAttachment))
	mux.HandleFunc("GET /attachments/{filename}", s.requireAuth(s.getAttachment))

	if s.cfg.AuthType != "read_only" {
		mux.HandleFunc("POST /api/notes", s.requireAuth(s.createNote))
		mux.HandleFunc("PATCH /api/notes/{title}", s.requireAuth(s.updateNote))
		mux.HandleFunc("DELETE /api/notes/{title}", s.requireAuth(s.deleteNote))
		mux.HandleFunc("POST /api/attachments", s.requireAuth(s.uploadAttatchment))
	}
}

func registerFrontend(mux *http.ServeMux, dist fs.FS, prefix string) error {
	index, err := fs.ReadFile(dist, "index.html")
	if err != nil {
		return fmt.Errorf("read frontend inex: %w", err)
	}
	if !baseTagPattern.Match(index) {
		return errors.New("frontend index.html is missing its base tag")
	}

	base := []byte(`<base href="` + prefix + `/">`)
	index = baseTagPattern.ReplaceAllFunc(index, func([]byte) []byte {
		return base
	})

	servePage := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	}

	for _, route := range []string{"/{$}", "/login", "/new", "/search", "/note/{title}"} {
		mux.HandleFunc("GET "+route, servePage)
	}

	files := http.FileServerFS(dist)
	mux.HandleFunc("GET /{asset...}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("asset")
		info, err := fs.Stat(dist, name)
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})

	return nil
}

func (s *Server) getConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.cfg)
}

func writeOK(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, "OK")
}

func writeJSON[T any](w http.ResponseWriter, status int, value T) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.MarshalEncode(jsontext.NewEncoder(w), value); err != nil {
		slog.Error("write JSON response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, struct {
		Detail string `json:"detail"`
	}{
		Detail: detail,
	})
}

func writeInternalError(w http.ResponseWriter, err error) {
	slog.Error("handle request", "error", err)
	writeError(w, http.StatusInternalServerError, "Internal server error.")
}

func readJSON[T any](w http.ResponseWriter, r *http.Request, dst *T) bool {
	decoder := jsontext.NewDecoder(r.Body)
	if err := json.UnmarshalDecode(decoder, dst, json.RejectUnknownMembers(true)); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "Invalid JSON request.")
		return false
	}

	return true
}

func unixSeconds(at time.Time) float64 {
	return float64(at.Unix()) + float64(at.Nanosecond())/1e9
}
