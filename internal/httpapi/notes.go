package httpapi

import (
	"errors"
	"io/fs"
	"net/http"

	"github.com/ForbiddenR/snotes/internal/storage"
)

type noteStore interface {
	GetNote(title string) (storage.Note, error)
	CreateNote(title, content string) (storage.Note, error)
	UpdateNote(title string, update storage.NoteUpdate) (storage.Note, error)
	DeleteNote(title string) error
}

type createNoteRequest struct {
	Title   *string `json:"title"`
	Content string  `json:"content"`
}

type updateNoteRequest struct {
	NewTitle   *string `json:"newTitle"`
	NewContent *string `json:"newContent"`
}

type noteResponse struct {
	Title        string  `json:"title"`
	Content      string  `json:"content"`
	LastModified float64 `json:"lastModified"`
}

func (s *Server) getNode(w http.ResponseWriter, r *http.Request) {
	note, err := s.notes.GetNote(r.PathValue("title"))
	writeNoteResult(w, note, err)
}

func (s *Server) createNote(w http.ResponseWriter, r *http.Request) {
	var input createNoteRequest
	if !readJSON(w, r, &input) {
		return
	}
	if input.Title == nil {
		writeError(w, http.StatusUnprocessableEntity, "A note title is required.")
		return
	}

	note, err := s.notes.CreateNote(*input.Title, input.Content)
	writeNoteResult(w, note, err)
}

func (s *Server) updateNote(w http.ResponseWriter, r *http.Request) {
	var input *updateNoteRequest
	if !readJSON(w, r, &input) {
		return
	}
	if input == nil {
		writeError(w, http.StatusUnprocessableEntity, "A note update object is required.")
		return
	}

	note, err := s.notes.UpdateNote(r.PathValue("title"), storage.NoteUpdate{
		NewTitle:   input.NewTitle,
		NewContent: input.NewContent,
	})
	writeNoteResult(w, note, err)
}

func (s *Server) deleteNote(w http.ResponseWriter, r *http.Request) {
	if err := s.notes.DeleteNote(r.PathValue("title")); err != nil {
		writeNoteError(w, err)
		return
	}

	writeJSON[any](w, http.StatusOK, nil)
}

func writeNoteResult(w http.ResponseWriter, note storage.Note, err error) {
	if err != nil {
		writeNoteError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, noteResponse{
		Title:        note.Title,
		Content:      note.Content,
		LastModified: unixSeconds(note.ModifiedAt),
	})
}

func writeNoteError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrInvalidTitle):
		writeError(w, http.StatusBadRequest, "The specified note title contains invalid characters.")
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, "The specified note cannot be found.")
	case errors.Is(err, fs.ErrExist):
		writeError(w, http.StatusConflict, "Cannot create note. A note with the same title already exists.")
	default:
		writeInternalError(w, err)
	}
}
