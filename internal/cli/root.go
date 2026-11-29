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

// Package cli defines the windoof command line interface.
package cli

import (
	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// NewRoot builds the root command.
func NewRoot(version string) *cobra.Command {
	root := &cobra.Command{
		Use:           "windoof",
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
		// -v also shows Wine's full debug output (in the log and, for run, on screen).
		PersistentPreRun: func(cmd *cobra.Command, _ []string) {
			wine.Verbose, _ = cmd.Flags().GetBool("verbose")
		},
	}
	root.SetVersionTemplate("windoof {{.Version}}\n")
	root.PersistentFlags().BoolP("verbose", "v", false, "verbose output")
	root.AddCommand(newFixes())
	root.AddCommand(newDeps())
	root.AddCommand(newRun())
	root.AddCommand(newInstall())
	root.AddCommand(newList())
	root.AddCommand(newRm())
	root.AddCommand(newShell())
	root.AddCommand(newKill())
	root.AddCommand(newUpgrade())
	root.AddCommand(newLogs())
	root.AddCommand(newRuntime())
	root.AddCommand(newSetupGPTK())
	root.AddCommand(newDoctor())
	root.AddCommand(newSteam())
	return root
}
