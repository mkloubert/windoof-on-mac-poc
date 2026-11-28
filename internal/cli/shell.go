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
	"slices"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

var shellPrograms = []string{"winecfg", "regedit", "cmd", "explorer"}

func newShell() *cobra.Command {
	return &cobra.Command{
		Use: "shell <name> [winecfg|regedit|cmd|explorer]", Short: "Open a Wine tool in a prefix",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			prog := shellPrograms[0]
			if len(args) == 2 {
				prog = args[1]
			}
			if !slices.Contains(shellPrograms, prog) {
				return ui.ErrShellProgram(prog)
			}
			d, err := newLocalDeps(cmd)
			if err != nil {
				return err
			}
			name, err := resolvePrefix(d.Layout, args[0])
			if err != nil {
				return err
			}
			w, err := wineEnv(cmd.Context(), d, name)
			if err != nil {
				return err
			}
			c := w.Command(cmd.Context(), prog)
			c.Stdin, c.Stdout, c.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
			return c.Run()
		},
	}
}
