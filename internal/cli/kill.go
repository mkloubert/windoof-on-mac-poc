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
	"fmt"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func newKill() *cobra.Command {
	return &cobra.Command{
		Use: "kill <name>", Short: "Stop all Wine processes of a prefix", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := newLocalDeps(cmd)
			if err != nil {
				return err
			}
			name, err := resolvePrefix(d.Layout, args[0])
			if err != nil {
				return err
			}
			if err := stopWine(cmd.Context(), d, name); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgKilled(name))
			return nil
		},
	}
}
