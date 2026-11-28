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

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeygenKeepsExistingKeys(t *testing.T) {
	base := filepath.Join(t.TempDir(), "index")
	if err := run([]string{"keygen", base}); err != nil {
		t.Fatal(err)
	}
	key, _ := os.ReadFile(base + ".key")
	pub, _ := os.ReadFile(base + ".pub")
	err := run([]string{"keygen", base})
	if err == nil || !strings.Contains(err.Error(), base+".key") {
		t.Fatalf("second keygen: err %v", err)
	}
	if k, _ := os.ReadFile(base + ".key"); string(k) != string(key) {
		t.Error("private key was overwritten")
	}
	if p, _ := os.ReadFile(base + ".pub"); string(p) != string(pub) {
		t.Error("public key was overwritten")
	}
	// Only the .pub file exists: nothing is written either.
	other := filepath.Join(t.TempDir(), "x")
	os.WriteFile(other+".pub", []byte("old"), 0o644)
	if err := run([]string{"keygen", other}); err == nil {
		t.Fatal("keygen over an existing .pub file")
	}
	if _, err := os.Stat(other + ".key"); err == nil {
		t.Error(".key was written")
	}
}

func TestSignRejectsBadKey(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "k")
	os.WriteFile(key, []byte("c2hvcnQ=\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644)
	if err := run([]string{"sign", key, filepath.Join(dir, "f")}); err == nil || !strings.Contains(err.Error(), key) {
		t.Fatalf("err %v", err)
	}
}
