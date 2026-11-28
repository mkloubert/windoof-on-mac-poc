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

package cli

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// resolvePrefix turns the name a user typed into a prefix name. An app name
// is tried first, then a prefix name.
func resolvePrefix(layout paths.Layout, name string) (string, error) {
	a, ok, err := apps.Registry{Path: layout.Apps()}.Get(name)
	if err != nil {
		return "", err
	}
	if ok {
		return a.Prefix, nil
	}
	if prefix.ValidName(name) == nil && (prefix.Manager{Layout: layout}).Exists(name) {
		return name, nil
	}
	return "", ui.ErrNameNotFound(name)
}

// wineEnv returns the Wine environment of an existing prefix.
func wineEnv(ctx context.Context, d launch.Deps, name string) (wine.Env, error) {
	st, err := d.Prefixes.Load(name)
	if err != nil {
		return wine.Env{}, err
	}
	rt, err := launch.LoadRuntime(ctx, d, st.RuntimeID)
	if err != nil {
		return wine.Env{}, err
	}
	w := wine.Env{Runtime: rt, Prefix: d.Layout.Prefix(name)}
	if st.WoW64New {
		w.Arch = "wow64"
	}
	return w, nil
}

// stopWine runs "wineserver -k" for a prefix. A wineserver that is not
// running makes it exit with an error; that is not a failure here.
func stopWine(ctx context.Context, d launch.Deps, name string) error {
	w, err := wineEnv(ctx, d, name)
	if err != nil {
		return err
	}
	err = w.Server(ctx, "-k").Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return nil
	}
	return err
}

// readLine reads one line without the line end. At the end of the input it
// returns io.EOF, unless some text was read before.
func readLine(in *bufio.Reader) (string, error) {
	line, err := in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "", err
	}
	return strings.TrimSpace(line), nil
}
