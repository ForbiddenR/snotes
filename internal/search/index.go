package search

import "github.com/ForbiddenR/snotes/internal/storage"

type noteSource interface {
	ListNotes() ([]storage.NoteInfo, error)
	GetNote(title string) (storage.Note, error)
}
