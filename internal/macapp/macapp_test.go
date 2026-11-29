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

package macapp

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func TestWriteBundle(t *testing.T) {
	dir := t.TempDir()
	wpath := "/Users/Jörg O'Neil/my tools/windoof"
	app, err := Write(dir, "Steam (windoof)", wpath, []string{"steam", "open"}, []byte("ICON"))
	if err != nil {
		t.Fatal(err)
	}
	if app != filepath.Join(dir, "Steam (windoof).app") {
		t.Fatalf("app path %q", app)
	}
	plist, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<key>CFBundleIdentifier</key>\n\t<string>io.github.mkloubert.windoof.steam</string>",
		"<key>CFBundleExecutable</key>\n\t<string>launcher</string>",
		"<key>LSUIElement</key>\n\t<false/>",
	} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("plist misses %q:\n%s", want, plist)
		}
	}
	lp := filepath.Join(app, "Contents", "MacOS", "launcher")
	st, err := os.Stat(lp)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o755 {
		t.Errorf("launcher mode %v", st.Mode().Perm())
	}
	script, _ := os.ReadFile(lp)
	wantLine := "exec '/Users/Jörg O'\\''Neil/my tools/windoof' 'steam' 'open'\n"
	if !strings.HasPrefix(string(script), "#!/bin/sh\n") || !strings.HasSuffix(string(script), wantLine) {
		t.Errorf("launcher:\n%s", script)
	}
	icon, err := os.ReadFile(filepath.Join(app, "Contents", "Resources", "icon.icns"))
	if err != nil || string(icon) != "ICON" {
		t.Errorf("icon %q %v", icon, err)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "Resources", "windoof-app")); err != nil {
		t.Errorf("marker: %v", err)
	}
	if _, err := os.Stat(app + ".tmp"); err == nil {
		t.Error("tmp folder was left")
	}
}

func TestLauncherRunsWithOddPath(t *testing.T) {
	dir := t.TempDir()
	bindir := filepath.Join(dir, "bin ä'x")
	if err := os.MkdirAll(bindir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.txt")
	fake := filepath.Join(bindir, "windoof")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s|' \"$@\" > '"+out+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	app, err := Write(dir, "Steam (windoof)", fake, []string{"steam", "open"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(filepath.Join(app, "Contents", "MacOS", "launcher")).Run(); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(out)
	if string(got) != "steam|open|" {
		t.Errorf("got %q", got)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "Resources", "icon.icns")); err == nil {
		t.Error("icon written without data")
	}
}

func TestWriteReplacesOwnBundle(t *testing.T) {
	dir := t.TempDir()
	app, err := Write(dir, "Steam (windoof)", "/old/windoof", []string{"steam", "open"}, []byte("ICON"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Write(dir, "Steam (windoof)", "/new/windoof", []string{"steam", "open"}, nil); err != nil {
		t.Fatal(err)
	}
	script, _ := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "launcher"))
	if !strings.Contains(string(script), "'/new/windoof'") || strings.Contains(string(script), "/old/") {
		t.Errorf("launcher:\n%s", script)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "Resources", "icon.icns")); err == nil {
		t.Error("old icon is still there")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("leftovers in dir: %v", entries)
	}
}

func TestWriteRefusesForeignBundle(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "Steam (windoof).app")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(app, "Contents", "Info.plist")
	if err := os.WriteFile(mine, []byte("user"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Write(dir, "Steam (windoof)", "/w", nil, nil)
	if err == nil || !strings.Contains(err.Error(), ui.ErrMacAppForeign.Error()) {
		t.Fatalf("want foreign error, got %v", err)
	}
	if b, _ := os.ReadFile(mine); string(b) != "user" {
		t.Error("foreign bundle was changed")
	}
	if _, err := os.Stat(app + ".tmp"); err == nil {
		t.Error("tmp folder was left")
	}
}

func TestWriteRefusesForeignFileAndBadName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "X.app"), []byte("f"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(dir, "X", "/w", nil, nil); err == nil {
		t.Error("want error for a file")
	}
	for _, n := range []string{"", ".", "..", "a/b", "../x"} {
		if _, err := Write(dir, n, "/w", nil, nil); err == nil {
			t.Errorf("name %q accepted", n)
		}
	}
}

func mkBundle(t *testing.T, path string, marker bool) {
	t.Helper()
	res := filepath.Join(path, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}
	if marker {
		if err := os.WriteFile(filepath.Join(res, "windoof-app"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWriteRefusesForeignOldAndTmp(t *testing.T) {
	for _, suffix := range []string{".app.old", ".app.tmp"} {
		dir := t.TempDir()
		foreign := filepath.Join(dir, "S"+suffix)
		mkBundle(t, foreign, false)
		_, err := Write(dir, "S", "/w", nil, nil)
		if err == nil || !strings.Contains(err.Error(), ui.ErrMacAppForeign.Error()) {
			t.Errorf("%s: want foreign error, got %v", suffix, err)
		}
		if _, err := os.Stat(filepath.Join(foreign, "keep")); err != nil {
			t.Errorf("%s: foreign folder was changed", suffix)
		}
	}
}

func TestWriteCleansOwnLeftovers(t *testing.T) {
	dir := t.TempDir()
	mkBundle(t, filepath.Join(dir, "S.app.old"), true)
	mkBundle(t, filepath.Join(dir, "S.app.tmp"), true)
	if _, err := Write(dir, "S", "/w", nil, nil); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "S.app" {
		t.Errorf("leftovers: %v", entries)
	}
}

func TestWriteEscapesPlistName(t *testing.T) {
	dir := t.TempDir()
	app, err := Write(dir, "A&B <x>", "/w", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if !strings.Contains(string(data), "A&amp;B &lt;x&gt;") {
		t.Errorf("not escaped:\n%s", data)
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	for {
		if _, err := d.Token(); err != nil {
			if err != io.EOF {
				t.Errorf("plist is not XML: %v", err)
			}
			break
		}
	}
}

func TestLauncherPassesShellCharsLiterally(t *testing.T) {
	dir := t.TempDir()
	bindir := filepath.Join(dir, "a $HOME `id`\nb")
	if err := os.MkdirAll(bindir, 0o755); err != nil {
		t.Skip("file system refuses the name")
	}
	out := filepath.Join(dir, "out.txt")
	fake := filepath.Join(bindir, "windoof")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho ok > '"+out+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	app, err := Write(dir, "S", fake, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(filepath.Join(app, "Contents", "MacOS", "launcher")).Run(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Error("fake windoof did not run")
	}
}

func TestLauncherExportsEnv(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out.txt")
	fake := filepath.Join(dir, "windoof")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s' \"$WINDOOF_HOME\" > '"+out+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	home := "/tmp/my home's $HOME `id` ä"
	app, err := WriteEnv(dir, "S", fake, nil, map[string]string{"WINDOOF_HOME": home}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(app, "Contents", "MacOS", "launcher"))
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(out); string(got) != home {
		t.Errorf("WINDOOF_HOME %q", got)
	}
	if _, err := WriteEnv(dir, "S", fake, nil, map[string]string{"A B": "x"}, nil); !errors.Is(err, ui.ErrMacAppBadEnv) {
		t.Errorf("bad name: %v", err)
	}
}

func TestRemoveOnlyOwnApp(t *testing.T) {
	dir := t.TempDir()
	if removed, err := Remove(dir, "S"); removed || err != nil {
		t.Errorf("missing: %v %v", removed, err)
	}
	app, err := Write(dir, "S", "/w", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if removed, err := Remove(dir, "S"); !removed || err != nil {
		t.Errorf("own: %v %v", removed, err)
	}
	if _, err := os.Lstat(app); !os.IsNotExist(err) {
		t.Errorf("own app still there: %v", err)
	}
	foreign := filepath.Join(dir, "F.app")
	if err := os.MkdirAll(filepath.Join(foreign, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if removed, err := Remove(dir, "F"); removed || !errors.Is(err, ui.ErrMacAppForeign) {
		t.Errorf("foreign: %v %v", removed, err)
	}
	if _, err := os.Stat(foreign); err != nil {
		t.Errorf("foreign app removed: %v", err)
	}
	if _, err := Remove(dir, "../x"); !errors.Is(err, ui.ErrMacAppBadName) {
		t.Errorf("bad name: %v", err)
	}
}
