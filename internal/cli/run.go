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
	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// ExitError carries the exit code of a Windows program to main.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return ui.MsgExitCode(e.Code) }

func newRun() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run <exe|name> [-- args...]",
		Short: "Start a Windows program",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var gfx config.Backend
			if cmd.Flags().Changed("gfx") {
				s, _ := cmd.Flags().GetString("gfx")
				b, err := config.ParseBackend(s)
				if err != nil {
					return err
				}
				gfx = b
			}
			prefixName, _ := cmd.Flags().GetString("prefix")
			rtSpec, _ := cmd.Flags().GetString("runtime")
			verbose, _ := cmd.Flags().GetBool("verbose")
			d, err := newLaunchDeps(cmd)
			if err != nil {
				return err
			}
			code, err := launch.Run(cmd.Context(), d, launch.Request{
				Target: args[0], Gfx: gfx, PrefixName: prefixName, RuntimeSpec: rtSpec,
				Args: args[1:], Verbose: verbose,
				Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}
			if code != 0 {
				return ExitError{Code: code}
			}
			return nil
		},
	}
	cmd.Flags().String("gfx", "auto", "graphics backend: auto, d3dmetal, dxmt, dxvk, wined3d or vulkan")
	cmd.Flags().String("prefix", "", "name of the prefix to use")
	cmd.Flags().String("runtime", "", "runtime for a new prefix (ID or path:/dir)")
	return cmd
}
