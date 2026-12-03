package search

import (
	"fmt"
	"strings"
	"unicode"
)

type queryTokenKind uint8

const (
	tokenEnd queryTokenKind = iota
	tokenWord
	tokenPhrase
	tokenField
	tokenDateRange
	tokenLeftParen
	tokenRightParen
	tokenAnd
	tokenOr
	tokenNot
)

type queryToken struct {
	kind queryTokenKind
	text string
}

type expressionKind uint8

const (
	exprTerm expressionKind = iota
	exprAll
	exprAnd
	exprOr
	exprNot
)

type expression struct {
	kind     expressionKind
	children []*expression
	term     searchTerm
}

type searchTerm struct {
	field       string
	value       string
	quoted      bool
	isDateRange bool
}

type queryParser struct {
	tokens []queryToken
	pos    int
}

const maxQueryNesting = 64

func parseQuery(text string) (*expression, error) {
	tokens, err := lexQuery(text)
	if err != nil {
		return nil, err
	}

	p := &queryParser{tokens: tokens}
	root, err := p.parseOr(0)
	if err != nil {
		return nil, err
	}
	if token := p.peek(); token.kind != tokenEnd {
		return nil, fmt.Errorf("%w: unexpected token %q", ErrInvalidQuery, token.text)
	}

	return root, nil
}

func (p *queryParser) parseOr(depth int) (*expression, error) {
	first, err := p.parseAnd(depth)
	if err != nil {
		return nil, err
	}

	children := []*expression{first}
	for p.accept(tokenOr) {
		child, err := p.parseAnd(depth)
		if err != nil {
			return nil, err
		}
		children = append(children, child)
	}

	if len(children) == 1 {
		return first, nil
	}

	return &expression{kind: exprOr, children: children}, nil
}

func (p *queryParser) parseAnd(depth int) (*expression, error) {
	first, err := p.parseUnary(depth)
	if err != nil {
		return nil, err
	}

	children := []*expression{first}

	for p.accept(tokenAnd) || startsOperand(p.peek().kind) {
		child, err := p.parseUnary(depth)
		if err != nil {
			return nil, err
		}
		children = append(children, child)
	}

	if len(children) == 1 {
		return first, nil
	}

	return &expression{kind: exprAnd, children: children}, nil
}

func (p *queryParser) parseUnary(depth int) (*expression, error) {
	negated := false
	for p.accept(tokenNot) {
		negated = !negated
	}

	var node *expression
	var err error

	if p.accept(tokenLeftParen) {
		if depth >= maxQueryNesting {
			return nil, fmt.Errorf("%w: too many nested parentheses", ErrInvalidQuery)
		}

		node, err = p.parseOr(depth + 1)
		if err != nil {
			return nil, err
		}
		if !p.accept(tokenRightParen) {
			return nil, fmt.Errorf("%w: missing closing parenthesis", ErrInvalidQuery)
		}
	} else {
		node, err = p.parseTerm()
		if err != nil {
			return nil, err
		}
	}

	if negated {
		return &expression{kind: exprNot, children: []*expression{node}}, nil
	}
	return node, nil
}

func (p *queryParser) parseTerm() (*expression, error) {
	var field string
	if p.peek().kind == tokenField {
		field = p.peek().text
		p.pos++
	}

	token := p.peek()
	switch token.kind {
	case tokenWord, tokenPhrase, tokenDateRange:
		p.pos++
	default:
		return nil, fmt.Errorf("%w: expected a word, phrase, or date range", ErrInvalidQuery)
	}

	value := token.text
	if strings.TrimSpace(value) == "" {
		return nil, fmt.Errorf("%w: empty search term", ErrInvalidQuery)
	}

	if field == "" && token.kind == tokenWord {
		switch {
		case value == "*":
			return &expression{kind: exprAll}, nil

		case strings.HasPrefix(value, "#"):
			value = strings.ToLower(value[1:])
			if !tagNamePattern.MatchString(value) {
				return nil, fmt.Errorf("%w: invalid hashtag", ErrInvalidQuery)
			}
			field = "tags"
		}
	}

	if token.kind == tokenDateRange {
		parts := strings.Fields(value)
		if len(parts) != 3 || !strings.EqualFold(parts[1], "to") {
			return nil, fmt.Errorf("%w: expected [start to end]", ErrInvalidQuery)
		}
	}

	return &expression{
		kind: exprTerm,
		term: searchTerm{
			field:       field,
			value:       value,
			quoted:      token.kind == tokenPhrase,
			isDateRange: token.kind == tokenDateRange,
		},
	}, nil
}

func (p *queryParser) peek() queryToken {
	return p.tokens[p.pos]
}

func (p *queryParser) accept(kind queryTokenKind) bool {
	if p.peek().kind != kind {
		return false
	}
	p.pos++
	return true
}

func startsOperand(kind queryTokenKind) bool {
	switch kind {
	case tokenWord, tokenPhrase, tokenField, tokenLeftParen, tokenNot:
		return true
	default:
		return false
	}
}

func lexQuery(text string) ([]queryToken, error) {
	var tokens []queryToken

	for text = strings.TrimSpace(text); text != ""; text = strings.TrimLeftFunc(text, unicode.IsSpace) {
		if field := fieldPrefix(text); field != "" {
			tokens = append(tokens, queryToken{kind: tokenField, text: field})
			text = text[len(field)+1:]
			continue
		}

		switch text[0] {
		case '(':
			tokens = append(tokens, queryToken{kind: tokenLeftParen, text: "("})
			text = text[1:]
			continue
		case ')':
			tokens = append(tokens, queryToken{kind: tokenRightParen, text: ")"})
			text = text[1:]
			continue
		case '"':
			value, rest, err := readPhrase(text)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, queryToken{kind: tokenPhrase, text: value})
			text = rest
			continue
		case '[':
			if n := len(tokens); n > 0 && tokens[n-1] == (queryToken{
				kind: tokenField,
				text: "last_modified",
			}) {
				end := strings.IndexByte(text, ']')
				if end < 0 {
					return nil, fmt.Errorf("%w: missing closing breacket", ErrInvalidQuery)
				}
				tokens = append(tokens, queryToken{kind: tokenDateRange, text: text[1:end]})
				text = text[end+1:]
				continue
			}
		}

		end := strings.IndexFunc(text, func(r rune) bool {
			return unicode.IsSpace(r) || r == '(' || r == ')' || r == '"'
		})
		if end < 0 {
			end = len(text)
		}

		word := text[:end]
		kind := tokenWord
		switch word {
		case "AND":
			kind = tokenAnd
		case "OR":
			kind = tokenOr
		case "NOT":
			kind = tokenNot
		}

		tokens = append(tokens, queryToken{kind: kind, text: word})
		text = text[end:]
	}

	return append(tokens, queryToken{kind: tokenEnd}), nil
}

func fieldPrefix(text string) string {
	for _, field := range [...]string{"title", "content", "tags", "last_modified"} {
		if strings.HasPrefix(text, field+":") {
			return field
		}
	}
	return ""
}

func readPhrase(text string) (value, rest string, err error) {
	var phrase strings.Builder

	for i := 1; i < len(text); i++ {
		c := text[i]
		if c == '"' {
			return phrase.String(), text[i+1:], nil
		}

		if c == '\\' && i+1 < len(text) {
			next := text[i+1]
			if next == '"' || next == '\\' {
				phrase.WriteByte(next)
				i++
				continue
			}
		}
		phrase.WriteByte(c)
	}

	return "", "", fmt.Errorf("%w: unclosed quoted phrase", ErrInvalidQuery)
}
