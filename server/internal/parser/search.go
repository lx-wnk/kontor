package parser

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Snippet is the place in a conversation where a searched text occurs.
type Snippet struct {
	Before string `json:"before"`
	Match  string `json:"match"`
	After  string `json:"after"`
}

const (
	snippetRunesBefore = 60
	snippetRunesAfter  = 160
)

var whitespace = regexp.MustCompile(`\s+`)

// TextSearch finds a text, ignoring case and the kind of whitespace, in what the user and the agent said.
type TextSearch struct {
	text *regexp.Regexp
	// hint is in every raw JSONL line that can match: the longest part of the text
	// without whitespace or anything JSON escapes, whose case folds byte by byte
	// (except U+017F for "s"). May be empty.
	hint []byte
}

func NewTextSearch(text string) *TextSearch {
	text = strings.ToValidUTF8(text, "\uFFFD") // else the pattern would not compile
	s := &TextSearch{text: regexp.MustCompile("(?i)" + whitespace.ReplaceAllString(regexp.QuoteMeta(text), `\s+`))}
	for _, part := range strings.FieldsFunc(text, func(r rune) bool {
		return r <= ' ' || r >= utf8.RuneSelf || r == '"' || r == '\\'
	}) {
		if len(part) > len(s.hint) {
			s.hint = []byte(strings.ToLower(part))
		}
	}
	return s
}

// First returns the first match in the transcript at path, or nil.
func (s *TextSearch) First(ctx context.Context, path string) (*Snippet, error) {
	var folded []byte
	var hit *Snippet
	_, err := eachLine(ctx, path, 0, func(line []byte) bool {
		folded = foldASCII(folded, line)
		if bytes.Contains(folded, s.hint) {
			hit = s.inLine(string(line))
		}
		return hit == nil
	})
	return hit, err
}

// eachLine calls fn for every line of the file from offset on until fn returns false.
// next is the offset after the last complete line read. line is only valid during the call.
func eachLine(ctx context.Context, path string, offset int64, fn func(line []byte) bool) (next int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return offset, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	next = offset
	r := bufio.NewReaderSize(f, 256*1024)
	var line []byte
	for {
		if err := ctx.Err(); err != nil {
			return next, err
		}
		// No length limit, unlike a Scanner: a pasted image makes a line of many MB.
		line = line[:0]
		var part []byte
		for err = bufio.ErrBufferFull; errors.Is(err, bufio.ErrBufferFull); {
			part, err = r.ReadSlice('\n')
			line = append(line, part...)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return next, err
		}
		if err == nil {
			next += int64(len(line))
		}
		if !fn(line) || err != nil {
			return next, nil
		}
	}
}

func (s *TextSearch) inLine(line string) *Snippet {
	for _, m := range parseOutputMessages(line, false) {
		if m.Role != "human" && m.Role != "assistant" {
			continue
		}
		if hit := s.In(m.Content); hit != nil {
			return hit
		}
	}
	return nil
}

// In returns the first match in content, or nil.
func (s *TextSearch) In(content string) *Snippet {
	at := s.text.FindStringIndex(content)
	if at == nil {
		return nil
	}
	before, after := []rune(content[:at[0]]), []rune(content[at[1]:])
	hit := &Snippet{Match: oneLine(content[at[0]:at[1]])}
	if len(before) > snippetRunesBefore {
		hit.Before = "…" + oneLine(string(before[len(before)-snippetRunesBefore:]))
	} else {
		hit.Before = oneLine(string(before))
	}
	if len(after) > snippetRunesAfter {
		hit.After = oneLine(string(after[:snippetRunesAfter])) + "…"
	} else {
		hit.After = oneLine(string(after))
	}
	return hit
}

func oneLine(s string) string { return whitespace.ReplaceAllString(s, " ") }

// foldASCII writes src with A-Z in lower case to dst and returns it.
func foldASCII(dst, src []byte) []byte {
	dst = append(dst[:0], src...)
	for i, c := range dst {
		if 'A' <= c && c <= 'Z' {
			dst[i] = c + ('a' - 'A')
		}
	}
	return dst
}
