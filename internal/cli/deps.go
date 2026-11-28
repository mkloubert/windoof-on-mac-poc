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
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// installDeps installs verbs into the prefix name with the prefix lock held.
// The output of the installers goes to the log of the prefix.
func installDeps(ctx context.Context, d launch.Deps, name string, verbs []string, out io.Writer) error {
	unlock, err := d.Prefixes.Lock(name)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := d.Prefixes.Load(name)
	if err != nil {
		return err
	}
	w, err := wineEnv(ctx, d, name)
	if err != nil {
		return err
	}
	logFile, err := launch.OpenLog(d, name)
	if err != nil {
		return err
	}
	defer logFile.Close()
	w.Log = logFile
	for _, verb := range verbs {
		fmt.Fprintln(out, ui.MsgDepInstalling(verb))
		if err := d.DepInstaller.Install(ctx, verb, &st, w); err != nil {
			return ui.WithLog(err, logFile.Name())
		}
		if err := d.Prefixes.Save(st); err != nil {
			return err
		}
		fmt.Fprintln(out, ui.MsgDepInstalled(verb))
	}
	return nil
}

func newDeps() *cobra.Command {
	return &cobra.Command{
		Use: "deps <name> <verb>...", Short: "Install dependencies into a prefix", Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := newLaunchDeps(cmd)
			if err != nil {
				return err
			}
			name, err := resolvePrefix(d.Layout, args[0])
			if err != nil {
				return err
			}
			return installDeps(cmd.Context(), d, name, args[1:], cmd.OutOrStdout())
		},
	}
}
