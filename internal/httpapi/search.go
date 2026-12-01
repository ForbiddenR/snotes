package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/ForbiddenR/snotes/internal/search"
)

type searchIndex interface {
	Search(text string, opts search.Options) ([]search.Result, error)
	Tags() ([]string, error)
}

type searchResultResponse struct {
	Title             string   `json:"title"`
	LastModified      float64  `json:"lastModified"`
	Score             *int     `json:"score"`
	TitleHighlights   *string  `json:"titleHighlights"`
	ContentHighlights *string  `json:"contentHighlights"`
	TagMatches        []string `json:"tagMatches"`
}

func (s *Server) searchNotes(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	if !query.Has("term") {
		writeError(w, http.StatusUnprocessableEntity, "A search term is required.")
		return
	}

	opts := search.Options{
		Sort:  query.Get("sort"),
		Order: query.Get("order"),
	}

	if query.Has("limit") {
		limit, err := strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 0 {
			writeError(w, http.StatusUnprocessableEntity, "Limit must be a non-negative integer.")
			return
		}
		opts.Limit = &limit
	}

	results, err := s.search.Search(query.Get("term"), opts)
	if err != nil {
		if errors.Is(err, search.ErrInvalidQuery) ||
		errors.Is(err, search.ErrInvalidOptions) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeInternalError(w, err)
		return
	}

	response := make([]searchResultResponse, 0, len(results))
	for _, result := range results {
		item := searchResultResponse {
			Title: result.Title,
			LastModified: unixSeconds(result.ModifiedAt),
			TagMatches: result.TagMatches,
		}

		if opts.Sort == "" || opts.Sort == "score" {
			item.Score = &result.Score
		}
		if result.TitleHighlights != "" {
			item.TitleHighlights = &result.TitleHighlights
		}
		if result.ContentHighlights != "" {
			item.ContentHighlights = &result.ContentHighlights
		}

		response = append(response, item)
	}

	writeJSON(w, http.StatusOK, response)
}

func (s *Server) listTags(w http.ResponseWriter, _ *http.Request) {
	tags, err := s.search.Tags()
	if err != nil {
		writeInternalError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, tags)
}
