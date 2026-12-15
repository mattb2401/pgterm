package pgterm

import (
	"bytes"

	"github.com/c-bata/go-prompt"
)

const esc = 0x1b

// keyParser hands go-prompt one key at a time. go-prompt treats everything it gets
// from a single read as one key, so when a key repeats quickly (a held arrow or
// backspace) several arrive together, are not recognised, and their raw escape
// codes end up in the query text.
type keyParser struct {
	prompt.ConsoleParser
	pending []byte // read from the terminal but not yet returned
}

func newKeyParser() *keyParser {
	return &keyParser{ConsoleParser: prompt.NewStandardInputParser()}
}

// Read returns the next key, or the next run of plain text.
func (p *keyParser) Read() ([]byte, error) {
	for {
		key, n := nextKey(p.pending)
		p.pending = p.pending[n:]
		if len(key) > 0 {
			return key, nil
		}
		if n > 0 {
			continue // skipped an unsupported key
		}
		b, err := p.ConsoleParser.Read()
		if err != nil || len(b) == 0 {
			return nil, err
		}
		p.pending = append(p.pending, b...)
	}
}

// nextKey returns the first key in b and how many bytes it used. The key is empty
// if those bytes are an unsupported escape sequence, which should be ignored. It
// uses no bytes if b is empty or ends partway through a sequence.
func nextKey(b []byte) (key []byte, n int) {
	if len(b) == 0 {
		return nil, 0
	}
	if b[0] != esc {
		if isControl(b[0]) {
			return b[:1], 1
		}
		for n < len(b) && b[n] != esc && !isControl(b[n]) {
			n++
		}
		return b[:n], n
	}

	// A known key: take the longest match, as some sequences start with another.
	for _, s := range prompt.ASCIISequences {
		if len(s.ASCIICode) > n && len(s.ASCIICode) > 1 && bytes.HasPrefix(b, s.ASCIICode) {
			n = len(s.ASCIICode)
		}
	}
	if n > 0 {
		return b[:n], n
	}

	switch {
	case len(b) == 1 || b[1] == esc:
		return b[:1], 1 // the Escape key itself
	case b[1] == '[':
		// ESC [ parameters, ended by a byte from '@' to '~'
		for i := 2; i < len(b); i++ {
			if b[i] >= '@' && b[i] <= '~' {
				return nil, i + 1
			}
		}
		return nil, 0
	case b[1] == 'O':
		if len(b) < 3 {
			return nil, 0
		}
		return nil, 3
	default:
		return nil, 2 // Alt plus a key
	}
}

// isControl reports whether c is a key of its own rather than text. Tabs and line
// breaks count as text so that pasting several lines does not run each one.
func isControl(c byte) bool {
	return (c < 0x20 && c != '\t' && c != '\r' && c != '\n') || c == 0x7f
}
