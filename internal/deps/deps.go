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

// Package deps installs dependency verbs (Visual C++, DirectX and so on) into a prefix.
package deps

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// Installer installs verbs from the index, or with winetricks as a fallback.
type Installer struct {
	Index    *index.Index
	Fetcher  download.Fetcher
	LookPath func(string) (string, error) // defaults to exec.LookPath
	TmpDir   string                       // defaults to os.TempDir()
	// ServerWait bounds the `wineserver -w` after an install (0: wait
	// until all Wine programs in the prefix have ended). In a prefix where
	// Steam runs, the wait would last until Steam ends. After the time is
	// up, the install counts as done: the installer itself has ended well.
	ServerWait time.Duration
}

var _ prefix.BoundedDepInstaller = Installer{}

// WithServerWait returns a copy of in that waits at most d for the Wine
// programs of an installer.
func (in Installer) WithServerWait(d time.Duration) prefix.DepInstaller {
	in.ServerWait = d
	return in
}

// Install installs verb into the prefix and records it in st.Deps. It does
// nothing if the verb is already recorded. The caller saves the state.
func (in Installer) Install(ctx context.Context, verb string, st *prefix.State, w wine.Env) error {
	if slices.Contains(st.Deps, verb) {
		return nil
	}
	var entries []index.DepManifest
	if in.Index != nil {
		entries = in.Index.Deps(verb)
	}
	if len(entries) > 0 {
		for _, m := range entries {
			if err := in.installEntry(ctx, verb, m, w); err != nil {
				return err
			}
		}
	} else if err := in.winetricks(ctx, verb, w); err != nil {
		return err
	}
	if err := in.waitServer(ctx, verb, w); err != nil {
		return err
	}
	st.Deps = append(st.Deps, verb)
	return nil
}

// waitServer waits until the Wine programs of the installer have ended:
// with no limit, or at most ServerWait. A wait that is cut off is written
// to the log and is no error.
func (in Installer) waitServer(ctx context.Context, verb string, w wine.Env) error {
	if in.ServerWait <= 0 {
		if err := w.Server(ctx, "-w").Run(); err != nil {
			return ui.ErrDepStep(verb, "wineserver", err)
		}
		return nil
	}
	wctx, cancel := context.WithTimeout(ctx, in.ServerWait)
	defer cancel()
	cmd := w.Server(wctx, "-w")
	// With a log that is not a file, Wait would also wait for the output
	// of children of the killed command.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() == nil && errors.Is(wctx.Err(), context.DeadlineExceeded) {
		if w.Log != nil {
			fmt.Fprintln(w.Log, ui.MsgDepServerWaitTimeout(verb, in.ServerWait))
		}
		return nil
	}
	if err != nil {
		return ui.ErrDepStep(verb, "wineserver", err)
	}
	return nil
}

func (in Installer) installEntry(ctx context.Context, verb string, m index.DepManifest, w wine.Env) error {
	file, err := in.Fetcher.Fetch(ctx, m.URL, m.SHA256)
	if err != nil {
		return err
	}
	if (m.Extract || len(m.UnpackArgs) > 0) && (m.Run == "" || filepath.IsAbs(m.Run) || strings.HasPrefix(m.Run, "/") || strings.ContainsAny(m.Run, `\:`) || !filepath.IsLocal(m.Run)) {
		return ui.ErrDepRunPath(verb, m.Run)
	}
	tmp := in.TmpDir
	if tmp == "" {
		tmp = os.TempDir()
	}
	work, err := os.MkdirTemp(tmp, "windoof-dep-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	var args []string
	switch {
	case m.Extract:
		root := filepath.Join(work, "x")
		if err := download.Extract(file, root, ""); err != nil {
			return err
		}
		args = append([]string{filepath.Join(root, m.Run)}, m.Args...)
	case len(m.UnpackArgs) > 0:
		// A self-extracting installer: unpack it with its own switches, then
		// run the real setup from the unpacked files.
		root := filepath.Join(work, "x")
		if err := os.MkdirAll(root, 0o755); err != nil {
			return err
		}
		named := filepath.Join(work, runName(verb, m))
		if err := linkOrCopy(file, named); err != nil {
			return err
		}
		unpack := []string{named}
		for _, a := range m.UnpackArgs {
			unpack = append(unpack, strings.ReplaceAll(a, "{dir}", wine.ZPath(root)))
		}
		if err := wine.InstallerResult(w.Command(ctx, unpack...).Run()); err != nil {
			return ui.ErrDepStep(verb, "wine", err)
		}
		args = append([]string{filepath.Join(root, m.Run)}, m.Args...)
	default:
		// Cached files have no extension, which Wine and msiexec may refuse.
		named := filepath.Join(work, runName(verb, m))
		if err := linkOrCopy(file, named); err != nil {
			return err
		}
		if m.Kind == "msi" {
			args = []string{"msiexec", "/i", wine.ZPath(named), "/qn"}
		} else {
			args = append([]string{named}, m.Args...)
		}
	}
	if err := wine.InstallerResult(w.Command(ctx, args...).Run()); err != nil {
		return ui.ErrDepStep(verb, "wine", err)
	}
	return nil
}

// runName is the file name a downloaded installer gets before it runs: the
// base name of its URL, or <verb>.exe / <verb>.msi if that has the wrong
// extension.
func runName(verb string, m index.DepManifest) string {
	ext := ".exe"
	if m.Kind == "msi" {
		ext = ".msi"
	}
	var base string
	if u, err := url.Parse(m.URL); err == nil {
		base = path.Base(u.Path)
	}
	if strings.EqualFold(path.Ext(base), ext) && filepath.IsLocal(base) && !strings.ContainsAny(base, `\:`) {
		return base
	}
	if name := verb + ext; filepath.IsLocal(name) && !strings.ContainsAny(name, `/\:`) {
		return name
	}
	return "setup" + ext
}

func linkOrCopy(src, dst string) error {
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (in Installer) winetricks(ctx context.Context, verb string, w wine.Env) error {
	look := in.LookPath
	if look == nil {
		look = exec.LookPath
	}
	bin, err := look("winetricks")
	if err != nil {
		return ui.ErrUnknownVerbNamed(verb)
	}
	cmd := exec.CommandContext(ctx, bin, "-q", verb)
	cmd.Env = append(w.Environ(os.Environ()),
		"WINE="+w.Runtime.Wine(), "WINESERVER="+w.Runtime.Wineserver())
	if w.Log != nil {
		cmd.Stdout, cmd.Stderr = w.Log, w.Log
	}
	if err := cmd.Run(); err != nil {
		return ui.ErrDepStep(verb, "winetricks", err)
	}
	return nil
}
