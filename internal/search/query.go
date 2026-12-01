package search

import (
	"cmp"
	"errors"
	"html"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxMatchesPerField = 32

var (
	ErrInvalidQuery   = errors.New("invalid search query")
	ErrInvalidOptions = errors.New("invalid search options")

	tagNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

type Options struct {
	Sort  string
	Order string
	Limit *int
}

type Result struct {
	Title             string
	ModifiedAt        time.Time
	Score             int
	TitleHighlights   string
	ContentHighlights string
	TagMatches        []string
}

type queryTerm struct {
	pattern *regexp.Regexp
	tag     string
}

func (i *Index) Search(text string, opts Options) ([]Result, error) {
	if opts.Sort == "" {
		opts.Sort = "score"
	}
	if opts.Order == "" {
		opts.Order = "desc"
	}

	switch opts.Sort {
	case "score", "title", "lastModified":
	default:
		return nil, ErrInvalidOptions
	}

	if opts.Order != "asc" && opts.Order != "desc" {
		return nil, ErrInvalidOptions
	}
	if opts.Limit != nil && *opts.Limit < 0 {
		return nil, ErrInvalidOptions
	}

	text = strings.TrimSpace(text)
	results := make([]Result, 0)
	if text == "" || (opts.Limit != nil && *opts.Limit == 0) {
		return results, nil
	}

	var terms []queryTerm
	if text != "*" {
		var err error
		terms, err = parseTerms(text)
		if err != nil {
			return nil, err
		}
	}

	docs, err := i.refresh()
	if err != nil {
		return nil, err
	}

	for _, doc := range docs {
		if result, ok := matchNote(doc, terms); ok {
			results = append(results, result)
		}
	}

	slices.SortFunc(results, func(a, b Result) int {
		var order int

		switch opts.Sort {
		case "title":
			order = cmp.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		case "lastModified":
			order = a.ModifiedAt.Compare(b.ModifiedAt)
		default:
			order = cmp.Compare(a.Score, b.Score)
		}

		if order == 0 {
			return cmp.Compare(a.Title, b.Title)
		}
		if opts.Order == "desc" {
			return -order
		}
		return order
	})

	if opts.Limit != nil && *opts.Limit < len(results) {
		results = results[:*opts.Limit]
	}
	return results, nil
}

func parseTerms(text string) ([]queryTerm, error) {
	var terms []queryTerm

	for text != "" {
		var value string
		quoted := text[0] == '"'

		if quoted {
			end := strings.IndexByte(text[1:], '"')
			if end < 0 {
				return nil, ErrInvalidQuery
			}
			value, text = text[1:end+1], text[end+2:]
			if text != "" {
				next, _ := utf8.DecodeRuneInString(text)
				if !unicode.IsSpace(next) {
					return nil, ErrInvalidQuery
				}
			}
		} else {
			end := strings.IndexFunc(text, unicode.IsSpace)
			if end < 0 {
				end = len(text)
			}
			value, text = text[:end], text[end:]
			if strings.ContainsRune(value, '"') {
				return nil, ErrInvalidQuery
			}
		}
		text = strings.TrimSpace(text)

		if !quoted && strings.HasPrefix(value, "#") {
			tag := strings.ToLower(value[1:])
			if !tagNamePattern.MatchString(tag) {
				return nil, ErrInvalidQuery
			}
			terms = append(terms, queryTerm{tag: tag})
			continue
		}

		words := strings.Fields(value)
		if len(words) == 0 {
			return nil, ErrInvalidQuery
		}

		for k := range words {
			words[k] = regexp.QuoteMeta(words[k])
		}
		pattern, err := regexp.Compile("(?i)" + strings.Join(words, `[\s\p{Z}]+`))
		if err != nil {
			return nil, ErrInvalidQuery
		}

		terms = append(terms, queryTerm{pattern: pattern})
	}

	return terms, nil
}

func matchNote(doc document, terms []queryTerm) (Result, bool) {
	result := Result{
		Title:      doc.note.Title,
		ModifiedAt: doc.note.ModifiedAt,
	}
	var titleHits, contentHits [][]int

	for _, term := range terms {
		if term.tag != "" {
			if _, found := slices.BinarySearch(doc.tags, term.tag); !found {
				return Result{}, false
			}
			result.TagMatches = append(result.TagMatches, term.tag)
			result.Score += 2
			continue
		}

		title := term.pattern.FindAllStringIndex(doc.note.Title, maxMatchesPerField)
		content := term.pattern.FindAllStringIndex(doc.note.Content, maxMatchesPerField)
		if len(title) == 0 && len(content) == 0 {
			return Result{}, false
		}

		titleHits = append(titleHits, title...)
		contentHits = append(contentHits, content...)

		result.Score += 2*len(title) + len(content)
	}

	slices.Sort(result.TagMatches)
	result.TagMatches = slices.Compact(result.TagMatches)

	result.TitleHighlights = highlight(doc.note.Title, titleHits, false)
	result.ContentHighlights = highlight(doc.note.Content, contentHits, true)

	if result.TitleHighlights == "" {
		if escaped := html.EscapeString(result.Title); escaped != result.Title {
			result.TitleHighlights = escaped
		}
	}

	return result, true
}

func highlight(text string, hits [][]int, snippet bool) string {
	if len(hits) == 0 {
		return ""
	}

	slices.SortFunc(hits, func(a, b []int) int {
		return cmp.Compare(a[0], b[0])
	})

	start, end := 0, len(text)
	if snippet {
		start = hits[0][0]
		for range 32 {
			if start == 0 {
				break
			}
			_, size := utf8.DecodeLastRuneInString(text[:start])
			start -= size
		}

		end = start
		for range 120 {
			if end == len(text) {
				break
			}
			_, size := utf8.DecodeRuneInString(text[end:])
			end += size
		}
	}

	var out strings.Builder
	if start > 0 {
		out.WriteString("…")
	}

	pos := start
	for k := 0; k < len(hits); {
		first, last := hits[k][0], hits[k][1]
		k++

		for k < len(hits) && hits[k][0] <= last {
			last = max(last, hits[k][1])
			k++
		}

		if first >= end {
			break
		}
		if last <= start {
			continue
		}

		first = max(first, start)
		last = min(last, end)

		out.WriteString(html.EscapeString(text[pos:first]))
		out.WriteString(`<b class="match">`)
		out.WriteString(html.EscapeString(text[first:last]))
		out.WriteString("</b>")
		pos = last
	}

	out.WriteString(html.EscapeString(text[pos:end]))
	if end < len(text) {
		out.WriteString("…")
	}

	return out.String()
}
