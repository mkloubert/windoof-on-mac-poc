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

package lnk_test

import (
	"encoding/binary"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/mkloubert/windoof-on-mac-poc/internal/lnk"
)

var shellLinkCLSID = []byte{0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}

const (
	flagIDList   = 1 << 0
	flagLinkInfo = 1 << 1
	flagRelPath  = 1 << 3
	flagWorkDir  = 1 << 4
	flagUnicode  = 1 << 7
)

func header(flags uint32) []byte {
	h := make([]byte, 0x4C)
	binary.LittleEndian.PutUint32(h[0:], 0x4C)
	copy(h[4:], shellLinkCLSID)
	binary.LittleEndian.PutUint32(h[20:], flags)
	return h
}

func u32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func utf16z(s string) []byte {
	var b []byte
	for _, c := range utf16.Encode([]rune(s + "\x00")) {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	return b
}

// linkInfo builds a LinkInfo block with a local base path. With unicode set
// it uses the long header with the Unicode offsets.
func linkInfo(base string, unicode bool) []byte {
	hdrSize := 0x1C
	if unicode {
		hdrSize = 0x24
	}
	vol := make([]byte, 0x10) // empty VolumeID: size 16, rest zero
	binary.LittleEndian.PutUint32(vol, 0x10)
	baseOff := hdrSize + len(vol)
	baseBytes := append([]byte(base), 0)
	suffixOff := baseOff + len(baseBytes)
	body := append(append([]byte{}, vol...), baseBytes...)
	body = append(body, 0) // empty CommonPathSuffix
	var uniBase []byte
	uniBaseOff := suffixOff + 1
	if unicode {
		uniBase = utf16z(base)
		body = append(body, uniBase...)
		body = append(body, 0, 0) // empty unicode suffix
	}
	var b []byte
	b = append(b, u32(uint32(hdrSize+len(body)))...)
	b = append(b, u32(uint32(hdrSize))...)
	b = append(b, u32(1)...) // VolumeIDAndLocalBasePath
	b = append(b, u32(uint32(hdrSize))...)
	b = append(b, u32(uint32(baseOff))...)
	b = append(b, u32(0)...) // CommonNetworkRelativeLinkOffset
	b = append(b, u32(uint32(suffixOff))...)
	if unicode {
		b = append(b, u32(uint32(uniBaseOff))...)
		b = append(b, u32(uint32(uniBaseOff+len(uniBase)))...)
	}
	return append(b, body...)
}

func stringData(s string, unicode bool) []byte {
	if unicode {
		n := len(utf16.Encode([]rune(s)))
		return append([]byte{byte(n), byte(n >> 8)}, utf16z(s)[:n*2]...)
	}
	return append([]byte{byte(len(s)), byte(len(s) >> 8)}, s...)
}

// buildLnk writes a link with LinkInfo (local base path) and a working directory.
func buildLnk(target string, unicode bool) []byte {
	flags := uint32(flagLinkInfo | flagWorkDir)
	if unicode {
		flags |= flagUnicode
	}
	b := header(flags)
	b = append(b, linkInfo(target, unicode)...)
	return append(b, stringData(`C:\Games`, unicode)...)
}

// buildRelLnk writes a link without LinkInfo that has only a relative path
// and a working directory.
func buildRelLnk(rel, workDir string, unicode bool) []byte {
	flags := uint32(flagRelPath | flagWorkDir)
	if unicode {
		flags |= flagUnicode
	}
	b := header(flags)
	b = append(b, stringData(rel, unicode)...)
	return append(b, stringData(workDir, unicode)...)
}

func write(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.lnk")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTargetLocalBasePath(t *testing.T) {
	for _, uni := range []bool{false, true} {
		got, err := lnk.Target(write(t, buildLnk(`C:\Games\W3\w3.exe`, uni)))
		if err != nil || got != `C:\Games\W3\w3.exe` {
			t.Errorf("unicode=%v: got %q, err %v", uni, got, err)
		}
	}
}

func TestTargetWithIDList(t *testing.T) {
	idList := []byte{0x04, 0x00, 0xAA, 0xBB, 0x00, 0x00}
	data := header(flagLinkInfo | flagIDList)
	data = append(data, 0x06, 0x00)
	data = append(data, idList...)
	data = append(data, linkInfo(`C:\a.exe`, false)...)
	got, err := lnk.Target(write(t, data))
	if err != nil || got != `C:\a.exe` {
		t.Errorf("got %q, err %v", got, err)
	}
}

func TestTargetUnicodeRelative(t *testing.T) {
	got, err := lnk.Target(write(t, buildRelLnk("C:\\Spiele\\Gr\u00f6\u00dfe\\spiel.exe", `C:\Spiele`, true)))
	if err != nil || got != "C:\\Spiele\\Gr\u00f6\u00dfe\\spiel.exe" {
		t.Errorf("absolute relative path: got %q, err %v", got, err)
	}
	got, err = lnk.Target(write(t, buildRelLnk(`.\Bin\g.exe`, `C:\Games\X`, true)))
	if err != nil || got != `C:\Games\X\Bin\g.exe` {
		t.Errorf("joined with working dir: got %q, err %v", got, err)
	}
	if _, err := lnk.Target(write(t, buildRelLnk(`.\g.exe`, `relative`, false))); err == nil {
		t.Error("relative path without absolute working dir must fail")
	}
}

func TestTargetGarbage(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	junk := make([]byte, 300)
	rnd.Read(junk)
	for name, data := range map[string][]byte{"random": junk, "empty": nil, "short": []byte{0x4C}} {
		if _, err := lnk.Target(write(t, data)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	if _, err := lnk.Target(filepath.Join(t.TempDir(), "missing.lnk")); err == nil {
		t.Error("missing file: want error")
	}
	bad := buildLnk(`C:\a.exe`, false)
	bad[4] ^= 0xFF // wrong CLSID
	if _, err := lnk.Target(write(t, bad)); err == nil {
		t.Error("wrong CLSID: want error")
	}
}

func TestTargetTruncatedNeverPanics(t *testing.T) {
	for _, full := range [][]byte{buildLnk(`C:\Games\w3.exe`, false), buildLnk(`C:\Games\w3.exe`, true), buildRelLnk(`C:\a.exe`, `C:\`, true)} {
		for n := 0; n < len(full); n++ {
			lnk.Target(write(t, full[:n])) // must not panic
		}
		// Corrupt sizes and offsets in place.
		for i := 0x4C; i < len(full); i++ {
			c := append([]byte{}, full...)
			c[i] = 0xFF
			lnk.Target(write(t, c))
		}
	}
}
