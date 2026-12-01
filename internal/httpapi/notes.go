package httpapi

import "github.com/ForbiddenR/snotes/internal/storage"

type noteStore interface {
	GetNote(title string) (storage.Note, error)
	CreateNote(title, content string) (storage.Note, error)
	UpdateNote(title string, update storage.NoteUpdate) (storage.Note, error)
	DeleteNote(title string) error
}
