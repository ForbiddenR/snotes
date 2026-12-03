package search

import (
	"cmp"
	"errors"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalidQuery   = errors.New("invalid search query")
	ErrInvalidOptions = errors.New("invalid search options")

	tagNamePattern    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	searchWordPattern = regexp.MustCompile(`[\pL\pM\pN_]+(-[\pL\pM\pN_]+)*`)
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

type textSpan struct {
	start int
	end   int
}

type queryHits struct {
	title   []textSpan
	content []textSpan
	tags    []string
	score   int
}

func (h *queryHits) merge(other queryHits) {
	h.title = append(h.title, other.title...)
	h.content = append(h.content, other.content...)
	h.tags = append(h.tags, other.tags...)
	h.score += other.score
}

type queryPredicate func(document) (queryHits, bool)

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
		return nil, fmt.Errorf("%w: sort %q", ErrInvalidOptions, opts.Sort)
	}
	if opts.Order != "asc" && opts.Order != "desc" {
		return nil, fmt.Errorf("%w: order %q", ErrInvalidOptions, opts.Order)
	}
	if opts.Limit != nil && *opts.Limit < 0 {
		return nil, fmt.Errorf("%w: limit must be non-negative", ErrInvalidOptions)
	}

	root, err := parseQuery(text)
	if err != nil {
		return nil, err
	}

	match, err := compileQuery(root, time.Now())
	if err != nil {
		return nil, err
	}

	notes, err := i.refresh()
	if err != nil {
		return nil, err
	}

	results := make([]Result, 0)
	for _, doc := range notes {
		hits, ok := match(doc)
		if !ok {
			continue
		}

		titleHighlights := renderHighlights(doc.note.Title, 0, len(doc.note.Title), hits.title)
		if len(hits.title) == 0 && titleHighlights == doc.note.Title {
			titleHighlights = ""
		}

		slices.Sort(hits.tags)
		results = append(results, Result{
			Title:             doc.note.Title,
			ModifiedAt:        doc.note.ModifiedAt,
			Score:             hits.score,
			TitleHighlights:   titleHighlights,
			ContentHighlights: renderSnippet(doc.note.Content, hits.content),
			TagMatches:        slices.Compact(hits.tags),
		})
	}

	slices.SortFunc(results, func(a, b Result) int {
		var order int
		switch opts.Sort {
		case "title":
			order = strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
		case "lastModified":
			order = a.ModifiedAt.Compare(b.ModifiedAt)
		case "score":
			order = cmp.Compare(a.Score, b.Score)
		}
		if order == 0 {
			return strings.Compare(a.Title, b.Title)
		}
		if opts.Order == "desc" {
			return -order
		}
		return order
	})

	if opts.Limit != nil && len(results) > *opts.Limit {
		results = results[:*opts.Limit]
	}
	return results, nil
}

func compileQuery(expr *expression, now time.Time) (queryPredicate, error) {
	if expr == nil {
		return nil, ErrInvalidQuery
	}

	switch expr.kind {
	case exprAll:
		return func(document) (queryHits, bool) {
			return queryHits{}, true
		}, nil

	case exprTerm:
		return compileTerm(expr.term, now)

	case exprNot:
		child, err := compileQuery(expr.children[0], now)
		if err != nil {
			return nil, err
		}
		return func(doc document) (queryHits, bool) {
			_, matched := child(doc)
			return queryHits{}, !matched
		}, nil

	case exprAnd, exprOr:
		children := make([]queryPredicate, 0, len(expr.children))
		for _, node := range expr.children {
			child, err := compileQuery(node, now)
			if err != nil {
				return nil, err
			}
			children = append(children, child)
		}

		requireAll := expr.kind == exprAnd
		return func(doc document) (queryHits, bool) {
			var hits queryHits
			matched := requireAll
			for _, child := range children {
				childHits, ok := child(doc)
				if !ok {
					if requireAll {
						return queryHits{}, false
					}
					continue
				}
				hits.merge(childHits)
				matched = true
			}
			return hits, matched
		}, nil

	default:
		return nil, ErrInvalidQuery
	}
}

func compileTerm(term searchTerm, now time.Time) (queryPredicate, error) {
	if term.field == "last_modified" {
		return compileModifiedDate(term, now)
	}
	if term.value == "" {
		return nil, fmt.Errorf("%w: empty term", ErrInvalidQuery)
	}

	wildcard := !term.quoted && strings.ContainsAny(term.value, "*?")
	pattern := regexp.QuoteMeta(term.value)
	if wildcard {
		pattern = strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(pattern)
	}
	if wildcard || term.field == "tags" {
		pattern = "^" + pattern + "$"
	}

	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidQuery, err)
	}

	return func(doc document) (queryHits, bool) {
		var hits queryHits
		switch term.field {
		case "tags":
			for _, tag := range doc.tags {
				if re.MatchString(tag) {
					hits.tags = append(hits.tags, tag)
				}
			}
		case "title":
			hits.title = findTextHits(doc.note.Title, re, wildcard)
		case "content":
			hits.content = findTextHits(doc.note.Content, re, wildcard)
		case "":
			hits.title = findTextHits(doc.note.Title, re, wildcard)
			hits.content = findTextHits(doc.note.Content, re, wildcard)
		}

		if len(hits.title) > 0 {
			hits.score += 3
		}
		if len(hits.tags) > 0 {
			hits.score += 2
		}
		if len(hits.content) > 0 {
			hits.score++
		}
		return hits, hits.score > 0
	}, nil
}

func findTextHits(text string, re *regexp.Regexp, wildcard bool) []textSpan {
	var hits []textSpan
	if wildcard {
		for _, word := range searchWordPattern.FindAllStringIndex(text, -1) {
			if re.MatchString(text[word[0]:word[1]]) {
				hits = append(hits, textSpan{start: word[0], end: word[1]})
			}
		}
		return hits
	}

	for _, match := range re.FindAllStringIndex(text, -1) {
		hits = append(hits, textSpan{start: match[0], end: match[1]})
	}
	return hits
}

func compileModifiedDate(term searchTerm, now time.Time) (queryPredicate, error) {
	first, last := term.value, term.value
	if term.isDateRange {
		parts := strings.Fields(term.value)
		if len(parts) != 3 || !strings.EqualFold(parts[1], "to") {
			return nil, fmt.Errorf("%w: invalid date range %q", ErrInvalidQuery, term.value)
		}
		first, last = parts[0], parts[2]
	}

	from, err := parseSearchDate(first, now)
	if err != nil {
		return nil, err
	}
	through, err := parseSearchDate(last, now)
	if err != nil {
		return nil, err
	}
	if through.Before(from) {
		return nil, fmt.Errorf("%w: date range ends before it starts", ErrInvalidQuery)
	}

	until := through.AddDate(0, 0, 1)
	return func(doc document) (queryHits, bool) {
		return queryHits{}, !doc.note.ModifiedAt.Before(from) && doc.note.ModifiedAt.Before(until)
	}, nil
}

func parseSearchDate(value string, now time.Time) (time.Time, error) {
	if strings.EqualFold(value, "today") {
		year, month, day := now.Date()
		return time.Date(year, month, day, 0, 0, 0, 0, now.Location()), nil
	}

	date, err := time.ParseInLocation("20060102", value, now.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: invalid date %q", ErrInvalidQuery, value)
	}
	return date, nil
}

func renderSnippet(text string, hits []textSpan) string {
	if len(hits) == 0 {
		return ""
	}

	first := slices.MinFunc(hits, func(a, b textSpan) int {
		return cmp.Compare(a.start, b.start)
	})

	start := first.start
	for n := 0; n < 40 && start > 0; n++ {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	end := start
	for n := 0; n < 160 && end < len(text); n++ {
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}

	snippet := renderHighlights(text, start, end, hits)
	if start > 0 {
		snippet = "…" + snippet
	}
	if end < len(text) {
		snippet += "…"
	}
	return snippet
}

func renderHighlights(text string, start, end int, hits []textSpan) string {
	slices.SortFunc(hits, func(a, b textSpan) int {
		return cmp.Compare(a.start, b.start)
	})

	var output strings.Builder
	cursor := start
	for i := 0; i < len(hits); {
		hit := hits[i]
		i++
		for i < len(hits) && hits[i].start < hit.end {
			hit.end = max(hit.end, hits[i].end)
			i++
		}

		left := max(start, hit.start)
		right := min(end, hit.end)
		if left >= right {
			continue
		}

		output.WriteString(html.EscapeString(text[cursor:left]))
		output.WriteString(`<strong class="match">`)
		output.WriteString(html.EscapeString(text[left:right]))
		output.WriteString(`</strong>`)
		cursor = right
	}
	output.WriteString(html.EscapeString(text[cursor:end]))
	return output.String()
}
