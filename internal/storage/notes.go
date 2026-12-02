package storage

import (
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"
	"unicode"
)

var ErrInvalidTitle = errors.New("invalid note title")

type NoteInfo struct {
	Title      string
	ModifiedAt time.Time
	Size       int64
}

type Note struct {
	NoteInfo
	Content string
}

type NoteUpdate struct {
	NewTitle   *string
	NewContent *string
}

func (s *Store) GetNote(title string) (Note, error) {
	name, err := noteFilename(title)
	if err != nil {
		return Note{}, err
	}

	s.noteMu.RLock()
	defer s.noteMu.RUnlock()

	return s.readNote(name)
}

func (s *Store) ListNotes() ([]NoteInfo, error) {
	s.noteMu.RLock()
	defer s.noteMu.RUnlock()

	entries, err := fs.ReadDir(s.data.FS(), ".")
	if err != nil {
		return nil, err
	}

	notes := make([]NoteInfo, 0)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".md") || !entry.Type().IsRegular() {
			continue
		}

		title := strings.TrimSuffix(name, ".md")
		if _, err := noteFilename(title); err != nil {
			continue
		}

		info, err := entry.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode().IsRegular() {
			notes = append(notes, makeNoteInfo(name, info))
		}
	}

	return notes, nil
}

func (s *Store) CreateNote(title, content string) (Note, error) {
	name, err := noteFilename(strings.TrimSpace(title))
	if err != nil {
		return Note{}, err
	}

	s.noteMu.Lock()
	defer s.noteMu.Unlock()

	if err := s.writeNote(name, content, 0o600, false); err != nil {
		return Note{}, err
	}

	return s.readNote(name)
}

func (s *Store) UpdateNote(title string, update NoteUpdate) (Note, error) {
	name, err := noteFilename(title)
	if err != nil {
		return Note{}, err
	}

	newName := name
	if update.NewTitle != nil {
		newName, err = noteFilename(strings.TrimSpace(*update.NewTitle))
		if err != nil {
			return Note{}, err
		}
	}

	s.noteMu.Lock()
	defer s.noteMu.Unlock()

	info, err := s.noteStat(name)
	if err != nil {
		return Note{}, err
	}

	if name == newName {
		if update.NewContent != nil {
			if err := s.writeNote(name, *update.NewContent, info.Mode(), true); err != nil {
				return Note{}, err
			}
		}
		return s.readNote(name)
	}

	if update.NewContent == nil {
		err = s.data.Link(name, newName)
	} else {
		err = s.writeNote(newName, *update.NewContent, info.Mode(), false)
	}
	if err != nil {
		return Note{}, err
	}

	if err := s.data.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Note{}, errors.Join(err, s.data.Remove(newName))
	}

	return s.readNote(newName)
}

func (s *Store) DeleteNote(title string) error {
	name, err := noteFilename(title)
	if err != nil {
		return err
	}

	s.noteMu.Lock()
	defer s.noteMu.Unlock()

	if _, err := s.noteStat(name); err != nil {
		return err
	}

	return s.data.Remove(name)
}

func noteFilename(title string) (string, error) {
	if strings.TrimSpace(title) == "" || title == "." || title == ".." ||
		strings.ContainsAny(title, `<>:"/\|?*`) ||
		strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return "", ErrInvalidTitle
	}

	return title + ".md", nil
}

func (s *Store) noteStat(name string) (fs.FileInfo, error) {
	info, err := s.data.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	return info, nil
}

func (s *Store) readNote(name string) (Note, error) {
	if _, err := s.noteStat(name); err != nil {
		return Note{}, err
	}

	file, err := s.data.Open(name)
	if err != nil {
		return Note{}, nil
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return Note{}, err
	}
	if !info.Mode().IsRegular() {
		return Note{}, fs.ErrNotExist
	}

	content, err := io.ReadAll(file)
	if err != nil {
		return Note{}, err
	}

	return Note{
		NoteInfo: makeNoteInfo(name, info),
		Content:  string(content),
	}, nil
}

func makeNoteInfo(name string, info fs.FileInfo) NoteInfo {
	return NoteInfo{
		Title:      strings.TrimSuffix(name, ".md"),
		ModifiedAt: info.ModTime(),
		Size:       info.Size(),
	}
}

func (s *Store) writeNote(name, content string, mode fs.FileMode, replace bool) error {
	tempName := ".snotes-" + rand.Text() + ".tmp"
	file, err := s.data.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer s.data.Remove(tempName)

	_, writeErr := io.WriteString(file, content)
	if writeErr == nil {
		writeErr = file.Chmod(mode.Perm())
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}

	if replace {
		return s.data.Rename(tempName, name)
	}
	return s.data.Link(tempName, name)
}
