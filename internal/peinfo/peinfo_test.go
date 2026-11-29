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

package peinfo

import (
	"bytes"
	"debug/pe"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func buildPE(t *testing.T, arch string) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not in PATH")
	}
	out := filepath.Join(t.TempDir(), "t.exe")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-o", out, "./testdata/hello")
	cmd.Env = append(cmd.Environ(), "GOOS=windows", "GOARCH="+arch, "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	return out
}

func TestReadAmd64(t *testing.T) {
	info, err := Read(buildPE(t, "amd64"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Arch != "x86_64" {
		t.Errorf("Arch = %q", info.Arch)
	}
	if !slices.Contains(info.Imports, "kernel32.dll") {
		t.Errorf("Imports = %v", info.Imports)
	}
}

func TestRead386(t *testing.T) {
	info, err := Read(buildPE(t, "386"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Arch != "i386" {
		t.Errorf("Arch = %q", info.Arch)
	}
}

func TestReadCorruptImports(t *testing.T) {
	src := buildPE(t, "amd64")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	// Zero the thunk RVAs of the first import descriptor so the import table
	// is damaged while the headers stay valid for debug/pe.
	f, err := pe.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	var off uint32
	for _, sec := range f.Sections {
		if sec.Name == ".idata" {
			off = sec.Offset
		}
	}
	f.Close()
	if off == 0 {
		t.Skip("no .idata section in test PE")
	}
	clear(data[off : off+4])     // OriginalFirstThunk
	clear(data[off+16 : off+20]) // FirstThunk
	bad := filepath.Join(t.TempDir(), "bad.exe")
	if err := os.WriteFile(bad, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(bad); !errors.Is(err, ErrImports) {
		t.Errorf("err = %v, want ErrImports", err)
	}
}

func appendBytes(t *testing.T, src string, extra []byte) string {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "setup.exe")
	if err := os.WriteFile(out, append(data, extra...), 0o644); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIsInnoSetupVersionComment(t *testing.T) {
	// Building a PE with a version resource is not possible with the Go
	// toolchain here, so the version text check is tested directly.
	cases := []struct {
		vr   map[string]string
		want bool
	}{
		{map[string]string{"Comments": "This installation was built with Inno Setup."}, true},
		{map[string]string{"FileDescription": "Game Setup (INNO SETUP)"}, true},
		{map[string]string{"ProductName": "inno setup"}, true},
		{map[string]string{"ProductName": "Some Game"}, false},
		{nil, false},
	}
	for _, c := range cases {
		if got := hasInnoText(c.vr); got != c.want {
			t.Errorf("hasInnoText(%v) = %v, want %v", c.vr, got, c.want)
		}
	}
}

func TestIsInnoSetupLoaderMagic(t *testing.T) {
	path := appendBytes(t, buildPE(t, "amd64"), []byte("xx rDlPtS yy"))
	got, err := IsInnoSetup(path)
	if err != nil || !got {
		t.Errorf("IsInnoSetup = %v, %v; want true, nil", got, err)
	}
}

func TestIsInnoSetupMagicAcrossChunkBorder(t *testing.T) {
	data := bytes.Repeat([]byte{'a'}, 64<<10-3)
	data = append(data, "rDlPtS"...)
	got, err := scanForMagic(bytes.NewReader(data), innoMagic, innoScanLimit)
	if err != nil || !got {
		t.Errorf("scanForMagic = %v, %v; want true, nil", got, err)
	}
}

func TestIsInnoSetupMagicBeyondLimit(t *testing.T) {
	data := append(bytes.Repeat([]byte{'a'}, 100), "rDlPtS"...)
	got, err := scanForMagic(bytes.NewReader(data), innoMagic, 50)
	if err != nil || got {
		t.Errorf("scanForMagic = %v, %v; want false, nil", got, err)
	}
}

func TestIsInnoSetupPlainExe(t *testing.T) {
	got, err := IsInnoSetup(buildPE(t, "amd64"))
	if err != nil || got {
		t.Errorf("IsInnoSetup = %v, %v; want false, nil", got, err)
	}
}

func TestIsInnoSetupNotPE(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := IsInnoSetup(path)
	if err != nil || got {
		t.Errorf("IsInnoSetup = %v, %v; want false, nil", got, err)
	}
}

func TestIsInnoSetupMissingFile(t *testing.T) {
	if _, err := IsInnoSetup(filepath.Join(t.TempDir(), "none.exe")); err == nil {
		t.Error("want error for missing file")
	}
}
