package search

import (
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/ForbiddenR/snotes/internal/storage"
)

type noteSource interface {
	ListNotes() ([]storage.NoteInfo, error)
	GetNote(title string) (storage.Note, error)
}

type Index struct {
	source noteSource
	mu     sync.Mutex
	docs   map[string]document
}

type document struct {
	note storage.Note
	tags []string
}

var (
	markdownCode = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~|`[^`]*`")
	tagPattern   = regexp.MustCompile(`(?:^|[\s\p{Z}])#([A-Za-z0-9_-]+)`)
)

func New(source noteSource) (*Index, error) {
	index := &Index{source: source}
	if _, err := index.refresh(); err != nil {
		return nil, err
	}
	return index, nil
}

func (i *Index) refresh() ([]document, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	notes, err := i.source.ListNotes()
	if err != nil {
		return nil, err
	}

	next := make(map[string]document, len(notes))
	snapshot := make([]document, 0, len(notes))

	for _, info := range notes {
		doc, exists := i.docs[info.Title]

		if !exists || !doc.note.ModifiedAt.Equal(info.ModifiedAt) ||
			doc.note.Size != info.Size {
			note, err := i.source.GetNote(info.Title)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}

			doc = document{
				note: note,
				tags: extractTags(note.Content),
			}
		}

		next[info.Title] = doc
		snapshot = append(snapshot, doc)
	}

	i.docs = next
	return snapshot, nil
}

func (i *Index) Tags() ([]string, error) {
	docs, err := i.refresh()
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{})
	for _, doc := range docs {
		for _, tag := range doc.tags {
			seen[tag] = struct{}{}
		}
	}

	tags := make([]string, 0, len(seen))
	for tag := range seen {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	return tags, nil
}

func extractTags(content string) []string {
	text := markdownCode.ReplaceAllString(content, " ")

	var tags []string
	for _, match := range tagPattern.FindAllStringSubmatchIndex(text, -1) {
		start, end := match[2], match[3]
		if end < len(text) {
			next, _ := utf8.DecodeLastRuneInString(text[end:])
			if !unicode.IsSpace(next) {
				continue
			}
		}

		tags = append(tags, strings.ToLower(text[start:end]))
	}

	slices.Sort(tags)
	return slices.Compact(tags)
}
