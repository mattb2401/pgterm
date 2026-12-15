package pgterm

import (
	"errors"
	"reflect"
	"testing"

	"github.com/c-bata/go-prompt"
)

// fakeTerminal returns each chunk from one Read, then fails like an idle terminal.
type fakeTerminal struct {
	prompt.ConsoleParser
	chunks []string
}

func (f *fakeTerminal) Read() ([]byte, error) {
	if len(f.chunks) == 0 {
		return nil, errors.New("nothing to read")
	}
	b := []byte(f.chunks[0])
	f.chunks = f.chunks[1:]
	return b, nil
}

func TestKeyParser(t *testing.T) {
	const left, del = "\x1b[D", "\x1b[3~"
	tests := []struct {
		name   string
		chunks []string
		want   []string
	}{
		{"repeated arrows", []string{left + left + left}, []string{left, left, left}},
		{"repeated backspace", []string{"\x7f\x7f"}, []string{"\x7f", "\x7f"}},
		{"text between keys", []string{"ab" + left + "é" + del + "\r"}, []string{"ab", left, "é", del, "\r"}},
		{"split sequence", []string{"\x1b[", "D"}, []string{left}},
		{"unsupported keys", []string{"a\x1b[1;3D\x1bb\x1bOzc"}, []string{"a", "c"}},
		{"escape key", []string{"\x1b"}, []string{"\x1b"}},
		{"pasted lines", []string{"select 1\rfrom t;"}, []string{"select 1\rfrom t;"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &keyParser{ConsoleParser: &fakeTerminal{chunks: tt.chunks}}
			var got []string
			for {
				b, err := p.Read()
				if err != nil {
					break
				}
				got = append(got, string(b))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
