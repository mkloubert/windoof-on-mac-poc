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

// Package macapp writes the small Mac app bundle that starts Steam.
package macapp

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// BundleID is the bundle identifier of the app.
const BundleID = "io.github.mkloubert.windoof.steam"

// markerFile proves that windoof created a bundle.
const markerFile = "windoof-app"

// Write creates <dir>/<name>.app and returns its path. An existing bundle is
// replaced only if it has the windoof marker file.
func Write(dir, name, windoofPath string, args []string, icon []byte) (string, error) {
	return WriteEnv(dir, name, windoofPath, args, nil, icon)
}

// envName is a variable name the launcher can export.
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// WriteEnv is Write with environment variables that the launcher exports
// before it starts windoof (for example WINDOOF_HOME).
func WriteEnv(dir, name, windoofPath string, args []string, env map[string]string, icon []byte) (string, error) {
	for k := range env {
		if !envName.MatchString(k) {
			return "", fmt.Errorf("%w: %q", ui.ErrMacAppBadEnv, k)
		}
	}
	if badName(name) {
		return "", fmt.Errorf("%w: %q", ui.ErrMacAppBadName, name)
	}
	app := filepath.Join(dir, name+".app")
	tmp := app + ".tmp"

	if err := checkOwn(app); err != nil {
		return "", err
	}
	if err := checkOwn(tmp); err != nil {
		return "", err
	}
	old := app + ".old"
	if err := checkOwn(old); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if _, err := os.Lstat(tmp); err == nil {
		// Checked above: it is an old leftover of windoof.
		if err := os.RemoveAll(tmp); err != nil {
			return "", err
		}
	}
	if err := build(tmp, name, windoofPath, args, env, icon); err != nil {
		os.RemoveAll(tmp)
		return "", err
	}
	hadOld := false
	// An own leftover .old is removed only after the install worked.
	if _, err := os.Lstat(app); err == nil {
		// Checked above: it is our own bundle. A leftover .old is ours too.
		os.RemoveAll(old)
		if err := os.Rename(app, old); err != nil {
			os.RemoveAll(tmp)
			return "", err
		}
		hadOld = true
	}
	if err := os.Rename(tmp, app); err != nil {
		os.RemoveAll(tmp)
		if hadOld {
			if rerr := os.Rename(old, app); rerr != nil {
				return "", fmt.Errorf("%w: %v: %w", ui.ErrMacAppRestore, err, rerr)
			}
		}
		return "", err
	}
	// Both are windoof's own: checked above.
	os.RemoveAll(old)
	return app, nil
}

// Remove deletes <dir>/<name>.app, but only if windoof created it (it has
// the marker file). removed is false if there was no app. A foreign app is
// left as it is and the error wraps ui.ErrMacAppForeign.
func Remove(dir, name string) (removed bool, err error) {
	if badName(name) {
		return false, fmt.Errorf("%w: %q", ui.ErrMacAppBadName, name)
	}
	app := filepath.Join(dir, name+".app")
	if _, err := os.Lstat(app); os.IsNotExist(err) {
		return false, nil
	}
	if err := checkOwn(app); err != nil {
		return false, err
	}
	// Checked above: it is windoof's own bundle.
	if err := os.RemoveAll(app); err != nil {
		return false, err
	}
	return true, nil
}

// badName tells if name cannot be the name of an app in dir.
func badName(name string) bool {
	return name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00")
}

// checkOwn returns nil if path is missing or is a bundle with the marker.
func checkOwn(path string) error {
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%s: %w", path, ui.ErrMacAppForeign)
	}
	m, err := os.Lstat(filepath.Join(path, "Contents", "Resources", markerFile))
	if err != nil || !m.Mode().IsRegular() {
		return fmt.Errorf("%s: %w", path, ui.ErrMacAppForeign)
	}
	return nil
}

func build(root, name, windoofPath string, args []string, env map[string]string, icon []byte) error {
	contents := filepath.Join(root, "Contents")
	for _, d := range []string{"MacOS", "Resources"} {
		if err := os.MkdirAll(filepath.Join(contents, d), 0o755); err != nil {
			return err
		}
	}
	files := []struct {
		path string
		data []byte
		mode os.FileMode
	}{
		{filepath.Join(contents, "Info.plist"), infoPlist(name, icon != nil), 0o644},
		{filepath.Join(contents, "MacOS", "launcher"), launcher(windoofPath, args, env), 0o755},
		{filepath.Join(contents, "Resources", markerFile), []byte("created by windoof\n"), 0o644},
	}
	if icon != nil {
		files = append(files, struct {
			path string
			data []byte
			mode os.FileMode
		}{filepath.Join(contents, "Resources", "icon.icns"), icon, 0o644})
	}
	for _, f := range files {
		if err := os.WriteFile(f.path, f.data, f.mode); err != nil {
			return err
		}
		if err := os.Chmod(f.path, f.mode); err != nil {
			return err
		}
	}
	return nil
}

func infoPlist(name string, hasIcon bool) []byte {
	var esc bytes.Buffer
	xml.EscapeText(&esc, []byte(name))
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n")
	b.WriteString("<!DOCTYPE plist PUBLIC \"-//Apple//DTD PLIST 1.0//EN\" \"http://www.apple.com/DTDs/PropertyList-1.0.dtd\">\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	str := func(k, v string) { fmt.Fprintf(&b, "\t<key>%s</key>\n\t<string>%s</string>\n", k, v) }
	str("CFBundleIdentifier", BundleID)
	str("CFBundleName", esc.String())
	str("CFBundleDisplayName", esc.String())
	str("CFBundleExecutable", "launcher")
	str("CFBundlePackageType", "APPL")
	str("CFBundleVersion", "1")
	str("CFBundleShortVersionString", "1")
	if hasIcon {
		str("CFBundleIconFile", "icon")
	}
	b.WriteString("\t<key>LSUIElement</key>\n\t<false/>\n")
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

func launcher(windoofPath string, args []string, env map[string]string) []byte {
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	for _, k := range slices.Sorted(maps.Keys(env)) {
		b.WriteString("export " + k + "=" + shQuote(env[k]) + "\n")
	}
	b.WriteString("exec " + shQuote(windoofPath))
	for _, a := range args {
		b.WriteString(" " + shQuote(a))
	}
	b.WriteString("\n")
	return []byte(b.String())
}

// shQuote quotes s for /bin/sh with single quotes.
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
