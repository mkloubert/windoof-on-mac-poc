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

// Package lnk reads the target of a Windows shortcut (.lnk, MS-SHLLINK).
package lnk

import (
	"encoding/binary"
	"os"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	headerSize = 0x4C

	flagHasIDList   = 1 << 0
	flagHasLinkInfo = 1 << 1
	flagHasName     = 1 << 2
	flagHasRelPath  = 1 << 3
	flagHasWorkDir  = 1 << 4
	flagIsUnicode   = 1 << 7

	linkInfoLocal = 1 << 0 // VolumeIDAndLocalBasePath
	maxFileSize   = 1 << 20
)

var (
	shellLinkCLSID = [16]byte{0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}

	errNotLink   = ui.ErrLnkNotLink
	errTruncated = ui.ErrLnkTruncated
	errNoTarget  = ui.ErrLnkNoTarget
)

// Target returns the Windows path that the shortcut at path points to. It
// understands the header, the LinkInfo local base path and the relative path
// and working directory strings. Anything else is an error.
func Target(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return parse(data)
}

// reader reads little-endian values and fails instead of going out of range.
type reader struct {
	b   []byte
	err error
}

func (r *reader) at(off, n int) []byte {
	if r.err != nil {
		return nil
	}
	if off < 0 || n < 0 || off > len(r.b) || n > len(r.b)-off {
		r.err = errTruncated
		return nil
	}
	return r.b[off : off+n]
}

func (r *reader) u32(off int) int {
	b := r.at(off, 4)
	if b == nil {
		return 0
	}
	return int(binary.LittleEndian.Uint32(b))
}

func (r *reader) u16(off int) int {
	b := r.at(off, 2)
	if b == nil {
		return 0
	}
	return int(binary.LittleEndian.Uint16(b))
}

func parse(data []byte) (string, error) {
	if len(data) > maxFileSize {
		return "", errNotLink
	}
	r := &reader{b: data}
	if r.u32(0) != headerSize || r.err != nil {
		return "", errNotLink
	}
	if clsid := r.at(4, 16); clsid == nil || [16]byte(clsid) != shellLinkCLSID {
		return "", errNotLink
	}
	flags := r.u32(20)
	pos := headerSize
	if flags&flagHasIDList != 0 {
		pos += 2 + r.u16(pos)
	}
	var base string
	if flags&flagHasLinkInfo != 0 {
		size := r.u32(pos)
		info := r.at(pos, size)
		if info == nil {
			return "", errTruncated
		}
		base = localBasePath(info)
		pos += size
	}
	unicode := flags&flagIsUnicode != 0
	var rel, work string
	if flags&flagHasName != 0 {
		_, pos = stringData(r, pos, unicode)
	}
	if flags&flagHasRelPath != 0 {
		rel, pos = stringData(r, pos, unicode)
	}
	if flags&flagHasWorkDir != 0 {
		work, _ = stringData(r, pos, unicode)
	}
	if base != "" {
		return base, nil
	}
	// Without a local base path the relative path is the only hint. It is
	// usable alone when it is absolute, or together with the working directory.
	if isAbs(rel) {
		return rel, nil
	}
	if rel != "" && isAbs(work) {
		return strings.TrimRight(work, `\`) + `\` + restOfRel(rel), nil
	}
	if r.err != nil {
		return "", r.err
	}
	return "", errNoTarget
}

// restOfRel removes leading ".\" parts from a relative path.
func restOfRel(rel string) string {
	for strings.HasPrefix(rel, `.\`) {
		rel = rel[2:]
	}
	return rel
}

func isAbs(p string) bool {
	return len(p) >= 3 && p[1] == ':' && p[2] == '\\' && (p[0]|0x20 >= 'a' && p[0]|0x20 <= 'z')
}

// localBasePath returns LocalBasePath + CommonPathSuffix of a LinkInfo block,
// or "" if the block has none. The Unicode variants win when present.
func localBasePath(info []byte) string {
	r := &reader{b: info}
	hdr := r.u32(4)
	if r.u32(8)&linkInfoLocal == 0 || r.err != nil {
		return ""
	}
	base := cstring(info, r.u32(16), false)
	suffix := cstring(info, r.u32(24), false)
	if hdr >= 0x24 {
		if off := r.u32(28); off != 0 {
			base = cstring(info, off, true)
		}
		if off := r.u32(32); off != 0 {
			suffix = cstring(info, off, true)
		}
	}
	if r.err != nil {
		return ""
	}
	return base + suffix
}

// cstring reads a zero-terminated string at off. Bad offsets give "".
func cstring(b []byte, off int, wide bool) string {
	if off <= 0 || off >= len(b) {
		return ""
	}
	b = b[off:]
	if !wide {
		if i := indexZero(b); i >= 0 {
			b = b[:i]
		}
		return decodeANSI(b)
	}
	var u []uint16
	for i := 0; i+1 < len(b); i += 2 {
		c := binary.LittleEndian.Uint16(b[i:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

func indexZero(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return -1
}

// decodeANSI keeps valid UTF-8 and reads anything else as Latin-1.
func decodeANSI(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	rs := make([]rune, len(b))
	for i, c := range b {
		rs[i] = rune(c)
	}
	return string(rs)
}

// stringData reads one counted string and returns it and the next position.
func stringData(r *reader, pos int, unicode bool) (string, int) {
	n := r.u16(pos)
	pos += 2
	if unicode {
		b := r.at(pos, n*2)
		if b == nil {
			return "", pos
		}
		u := make([]uint16, n)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(b[i*2:])
		}
		return string(utf16.Decode(u)), pos + n*2
	}
	b := r.at(pos, n)
	if b == nil {
		return "", pos
	}
	return decodeANSI(b), pos + n
}
