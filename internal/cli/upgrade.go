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
	"github.com/mkloubert/windoof-on-mac-poc/internal/upgrade"
)

func newUpgrade() *cobra.Command {
	var o upgrade.Options
	var rollback bool
	cmd := &cobra.Command{
		Use:   "upgrade <name>",
		Short: "Upgrade the runtime, components or fixes of a prefix (with backup)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d, err := newLaunchDeps(cmd)
			if err != nil {
				return err
			}
			name, err := resolvePrefix(d.Layout, args[0])
			if err != nil {
				return err
			}
			if rollback {
				unlock, err := d.Prefixes.Lock(name)
				if err != nil {
					return err
				}
				defer unlock()
				idle, err := d.Prefixes.LockIdle(name)
				if err != nil {
					return err
				}
				defer idle()
				// Wine would overwrite the registry files when it stops.
				_ = stopWine(cmd.Context(), d, name)
				if err := d.Prefixes.Rollback(name); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), ui.MsgRolledBack(name))
				return nil
			}
			sum, err := upgrade.Run(cmd.Context(), d, name, o)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), sum)
			return nil
		},
	}
	cmd.Flags().StringVar(&o.Runtime, "runtime", "", "switch to this runtime (ID or path:/…)")
	cmd.Flags().BoolVar(&o.Components, "components", false, "move components to the index defaults")
	cmd.Flags().BoolVar(&o.Fixes, "fixes", false, "apply the fix of the last program again")
	cmd.Flags().BoolVar(&rollback, "rollback", false, "restore the last backup")
	cmd.MarkFlagsMutuallyExclusive("rollback", "runtime")
	cmd.MarkFlagsMutuallyExclusive("rollback", "components")
	cmd.MarkFlagsMutuallyExclusive("rollback", "fixes")
	return cmd
}
