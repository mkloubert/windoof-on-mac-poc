// WinDoof
// Copyright (C) 2026  Marcel Joachim Kloubert
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

// Package steam reads Steam library files: text VDF and app manifests.
package steam

import (
	"errors"
	"io"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	maxVDFSize  = 16 << 20
	maxVDFDepth = 64
)

// KV is one VDF node. A leaf has a Value. A block has Children.
type KV struct {
	Key      string
	Value    string
	Children []KV
}

// Get follows the keys down the tree. Keys match ignoring case.
func (k KV) Get(path ...string) (KV, bool) {
	cur := k
	for _, p := range path {
		found := false
		for _, c := range cur.Children {
			if strings.EqualFold(c.Key, p) {
				cur, found = c, true
				break
			}
		}
		if !found {
			return KV{}, false
		}
	}
	return cur, true
}

// ParseText parses text VDF. The result is a root node with an empty key
// whose children are the top level entries.
func ParseText(r io.Reader) (KV, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxVDFSize+1))
	if err != nil {
		return KV{}, err
	}
	if len(data) > maxVDFSize {
		return KV{}, errors.New(ui.ErrVDFTooBig)
	}
	p := &parser{s: string(data)}
	root := KV{}
	children, err := p.block(0, true)
	if err != nil {
		return KV{}, err
	}
	root.Children = children
	return root, nil
}

type parser struct {
	s   string
	pos int
}

type token struct {
	text string
	kind byte // 's' string, '{', '}', 0 for end
}

func (p *parser) next() (token, error) {
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			p.pos++
		case c == '/' && p.pos+1 < len(p.s) && p.s[p.pos+1] == '/':
			for p.pos < len(p.s) && p.s[p.pos] != '\n' {
				p.pos++
			}
		case c == '{' || c == '}':
			p.pos++
			return token{kind: c}, nil
		case c == '"':
			p.pos++
			return p.quoted()
		default:
			return token{}, errors.New(ui.ErrVDFUnexpected)
		}
	}
	return token{}, nil
}

func (p *parser) quoted() (token, error) {
	var b strings.Builder
	for p.pos < len(p.s) {
		c := p.s[p.pos]
		p.pos++
		switch c {
		case '"':
			return token{text: b.String(), kind: 's'}, nil
		case '\\':
			if p.pos >= len(p.s) {
				return token{}, errors.New(ui.ErrVDFUnterminated)
			}
			e := p.s[p.pos]
			p.pos++
			switch e {
			case '"', '\\':
				b.WriteByte(e)
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte('\\')
				b.WriteByte(e)
			}
		default:
			b.WriteByte(c)
		}
	}
	return token{}, errors.New(ui.ErrVDFUnterminated)
}

// block reads entries until "}" (or the end, for the top level).
func (p *parser) block(depth int, top bool) ([]KV, error) {
	if depth > maxVDFDepth {
		return nil, errors.New(ui.ErrVDFDepth)
	}
	var out []KV
	for {
		t, err := p.next()
		if err != nil {
			return nil, err
		}
		switch t.kind {
		case 0:
			if top {
				return out, nil
			}
			return nil, errors.New(ui.ErrVDFUnterminated)
		case '}':
			if top {
				return nil, errors.New(ui.ErrVDFUnexpected)
			}
			return out, nil
		case '{':
			return nil, errors.New(ui.ErrVDFUnexpected)
		}
		v, err := p.next()
		if err != nil {
			return nil, err
		}
		switch v.kind {
		case 's':
			out = append(out, KV{Key: t.text, Value: v.text})
		case '{':
			ch, err := p.block(depth+1, false)
			if err != nil {
				return nil, err
			}
			out = append(out, KV{Key: t.text, Children: ch})
		default:
			return nil, errors.New(ui.ErrVDFUnterminated)
		}
	}
}
