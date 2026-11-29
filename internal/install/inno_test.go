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

package install

import (
	"os"
	"path/filepath"
	"testing"
)

func writeInfo(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	if body != "" {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestGogInfoPrimaryTask(t *testing.T) {
	dir := writeInfo(t, "goggame-123.info", `{"name":"DOOM II","playTasks":[
{"isPrimary":false,"type":"FileTask","path":"other.exe"},
{"isPrimary":true,"type":"URLTask","path":"x"},
{"isPrimary":true,"type":"FileTask","path":"DOOM II.exe","arguments":"-a","workingDir":"sub","extra":1}]}`)
	title, task, ok, err := gogInfo(dir)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if title != "DOOM II" || task.Path != "DOOM II.exe" || task.Arguments != "-a" || task.WorkingDir != "sub" {
		t.Fatalf("got %q %+v", title, task)
	}
}

func TestGogInfoUmlautTitle(t *testing.T) {
	dir := writeInfo(t, "goggame-1.info", `{"name":"Ötzi: Teil 2/3","playTasks":[{"isPrimary":true,"type":"FileTask","path":"a.exe"}]}`)
	title, _, ok, err := gogInfo(dir)
	if err != nil || !ok || title != "Ötzi: Teil 2/3" {
		t.Fatalf("got %q ok=%v err=%v", title, ok, err)
	}
}

func TestGogInfoNoFile(t *testing.T) {
	_, _, ok, err := gogInfo(writeInfo(t, "", ""))
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestGogInfoNoPrimary(t *testing.T) {
	dir := writeInfo(t, "goggame-1.info", `{"name":"X","playTasks":[{"isPrimary":false,"type":"FileTask","path":"a.exe"}]}`)
	_, _, ok, err := gogInfo(dir)
	if ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestGogInfoBadJSON(t *testing.T) {
	dir := writeInfo(t, "goggame-1.info", `{not json`)
	if _, _, _, err := gogInfo(dir); err == nil {
		t.Fatal("want error")
	}
}

func TestSafeTitle(t *testing.T) {
	cases := map[string]string{
		"Ötzi: Teil 2/3": "Ötzi Teil 2 3",
		"  ..x.. ":       "x",
		"../..":          "",
		"..":             "",
		"a\\b\x00c":      "a b c",
		"Ünïcödé":        "Ünïcödé",
	}
	for in, want := range cases {
		if got := safeTitle(in); got != want {
			t.Errorf("safeTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
