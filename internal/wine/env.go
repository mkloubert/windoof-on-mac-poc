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

// Package wine builds the environment and commands to run Wine.
package wine

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
)

// DefaultDebug is the WINEDEBUG value used when neither Env.Debug nor
// Verbose is set. It keeps Wine's error messages (they go to the log) and
// hides the very noisy "fixme" messages.
const DefaultDebug = "fixme-all"

// Verbose is set once by the CLI for `-v`. Then WINEDEBUG is not set at
// all, so Wine prints its full default output (errors and fixme messages).
var Verbose bool

// Env describes how to run Wine for one prefix.
type Env struct {
	Runtime   runtime.Runtime
	Prefix    string
	Arch      string // "wow64" or ""
	Overrides map[string]string
	Extra     map[string]string
	Debug     bool
	Log       io.Writer // if set, stdout and stderr of all commands go here
}

// stripped reports whether an inherited variable must be removed.
// WINE*, DYLD_*, VK_* (Vulkan loader: drivers, layers) and CX_* (CrossOver)
// from the user's shell could change which Wine, driver or graphics backend
// runs. Only windoof sets them (through Extra). MVK_* and DXVK_* stay: they
// only tune a layer the user has chosen.
func stripped(name string) bool {
	return strings.HasPrefix(name, "WINE") || strings.HasPrefix(name, "DYLD_") ||
		strings.HasPrefix(name, "VK_") || strings.HasPrefix(name, "CX_")
}

// Environ returns base without Wine related variables, followed by the
// variables for this prefix and then Extra (sorted by name).
func (e Env) Environ(base []string) []string {
	out := make([]string, 0, len(base)+8)
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		if !stripped(name) {
			out = append(out, kv)
		}
	}
	out = append(out, "WINEPREFIX="+e.Prefix)
	if e.Arch != "" {
		out = append(out, "WINEARCH="+e.Arch)
	}
	if len(e.Overrides) > 0 {
		dlls := make([]string, 0, len(e.Overrides))
		for dll := range e.Overrides {
			dlls = append(dlls, dll)
		}
		slices.Sort(dlls)
		parts := make([]string, len(dlls))
		for i, dll := range dlls {
			parts[i] = dll + "=" + e.Overrides[dll]
		}
		out = append(out, "WINEDLLOVERRIDES="+strings.Join(parts, ";"))
	}
	if !e.Debug && !Verbose {
		out = append(out, "WINEDEBUG="+DefaultDebug)
	}
	keys := make([]string, 0, len(e.Extra))
	for k := range e.Extra {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		// Extra wins over everything set above and over base.
		prefix := k + "="
		out = slices.DeleteFunc(out, func(s string) bool { return strings.HasPrefix(s, prefix) })
		out = append(out, prefix+e.Extra[k])
	}
	return out
}

func (e Env) cmd(ctx context.Context, bin string, args []string) *exec.Cmd {
	c := exec.CommandContext(ctx, bin, args...)
	c.Env = e.Environ(os.Environ())
	if e.Log != nil {
		c.Stdout, c.Stderr = e.Log, e.Log
	}
	return c
}

// Command returns a command that runs Wine with args.
func (e Env) Command(ctx context.Context, args ...string) *exec.Cmd {
	return e.cmd(ctx, e.Runtime.Wine(), args)
}

// Server returns a command that runs wineserver with args.
func (e Env) Server(ctx context.Context, args ...string) *exec.Cmd {
	return e.cmd(ctx, e.Runtime.Wineserver(), args)
}

// ZPath turns an absolute unix path into the Z: drive path that Windows
// programs expect in their arguments.
func ZPath(unixPath string) string {
	return "Z:" + strings.ReplaceAll(unixPath, "/", `\`)
}

// installerOK are exit codes of Windows installers that mean success: 3010
// (a restart is needed) and 1638 (another version is already installed).
// Unix keeps only the low 8 bits of an exit code, so those count too.
var installerOK = []int{3010, 1638, 3010 & 0xff, 1638 & 0xff}

// InstallerResult returns nil if err is nil or the exit of an installer that
// still means success, and err otherwise.
func InstallerResult(err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && slices.Contains(installerOK, exitErr.ExitCode()) {
		return nil
	}
	return err
}
