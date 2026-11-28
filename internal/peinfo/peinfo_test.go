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
