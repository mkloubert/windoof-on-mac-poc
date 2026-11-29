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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/macapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steamapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// removePrefix stops Wine in the prefix and deletes the prefix, its app
// entries and its logs. The prefix lock is held meanwhile. If yes is not set,
// it asks on in/out first. It returns false if the user said no.
func removePrefix(ctx context.Context, d launch.Deps, name string, yes bool, in io.Reader, out io.Writer) (bool, error) {
	steamPrefix := isSteamPrefix(d, name)
	if !yes {
		prompt := ui.PromptConfirmRemove(name)
		if steamPrefix {
			prompt = ui.MsgRemoveSteamWarning(name)
		}
		fmt.Fprint(out, prompt)
		line, err := readLine(bufio.NewReader(in))
		if err != nil {
			line = ""
		}
		if a := strings.ToLower(line); a != "y" && a != "yes" {
			fmt.Fprintln(out, ui.MsgRemoveAborted())
			return false, nil
		}
	}
	unlock, err := d.Prefixes.Lock(name)
	if err != nil {
		return false, err
	}
	defer unlock()
	idle, err := d.Prefixes.LockIdle(name)
	if err != nil {
		return false, err
	}
	defer idle()
	// A prefix with a damaged state or a missing runtime can still be removed.
	_ = stopWine(ctx, d, name)
	if err := d.Prefixes.Remove(name); err != nil {
		return false, err
	}
	if err := d.Apps.RemoveByPrefix(name); err != nil {
		return false, err
	}
	if err := os.RemoveAll(d.Layout.Logs(name)); err != nil {
		return false, err
	}
	if steamPrefix {
		removeSteamApp(out)
	}
	return true, nil
}

// removeSteamApp removes the Mac app of `windoof steam setup`, but only if
// windoof created it. Problems are only notes: the prefix is gone already.
func removeSteamApp(out io.Writer) {
	dir, err := steamAppDir()
	if err != nil {
		return
	}
	app := filepath.Join(dir, steamAppName+".app")
	removed, err := macapp.Remove(dir, steamAppName)
	switch {
	case errors.Is(err, ui.ErrMacAppForeign):
		fmt.Fprintln(out, ui.MsgSteamAppForeignKept(app))
	case err != nil:
		fmt.Fprintln(out, ui.MsgSteamAppRemoveFailed(app, err))
	case removed:
		fmt.Fprintln(out, ui.MsgSteamAppRemoved(app))
	}
}

// isSteamPrefix reports whether name is the Steam prefix: by its kind, or by
// its name if the state cannot be read.
func isSteamPrefix(d launch.Deps, name string) bool {
	st, err := d.Prefixes.Load(name)
	if err != nil {
		return name == steamapp.PrefixName
	}
	return st.Kind == prefix.KindSteam
}

func newRm() *cobra.Command {
	cmd := &cobra.Command{
		Use: "rm <name>", Short: "Remove a prefix with its apps and logs", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := newLocalDeps(cmd)
			if err != nil {
				return err
			}
			name, err := resolvePrefix(d.Layout, args[0])
			if err != nil {
				return err
			}
			yes, _ := cmd.Flags().GetBool("yes")
			done, err := removePrefix(cmd.Context(), d, name, yes, cmd.InOrStdin(), cmd.ErrOrStderr())
			if err != nil || !done {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgRemoved(name))
			return nil
		},
	}
	cmd.Flags().BoolP("yes", "y", false, "do not ask for confirmation")
	return cmd
}
