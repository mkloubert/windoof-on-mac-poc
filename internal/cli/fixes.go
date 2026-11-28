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

func newFixes() *cobra.Command {
	cmd := &cobra.Command{Use: "fixes", Short: "Manage the fix database"}
	cmd.AddCommand(&cobra.Command{
		Use:   "update",
		Short: "Update the index and the fix database",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := loadIndex(cmd.Context(), true)
			if err != nil {
				return err
			}
			if e.Warn != "" {
				cmd.PrintErrln(e.Warn)
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgFixesUpdated(e.Index.Fixes.Count()))
			return nil
		},
	})
	return cmd
}
