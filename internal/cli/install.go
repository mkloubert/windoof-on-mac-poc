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
	"fmt"
	"io"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/install"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// chooser asks the user on the terminal which program to register.
func chooser(name string, in io.Reader, out io.Writer) func(opts []string) (string, error) {
	r := bufio.NewReader(in)
	return func(opts []string) (string, error) {
		if len(opts) == 0 {
			fmt.Fprintln(out, ui.MsgInstallChooseNone())
			fmt.Fprint(out, ui.MsgInstallAskPath())
			line, err := readLine(r)
			if err != nil || line == "" {
				return "", ui.ErrChooseNeedsExe(name)
			}
			return line, nil
		}
		fmt.Fprintln(out, ui.MsgInstallChoose())
		for i, o := range opts {
			fmt.Fprintf(out, "  %d) %s\n", i+1, o)
		}
		for {
			fmt.Fprint(out, ui.MsgInstallAskNumber(len(opts)))
			line, err := readLine(r)
			if err != nil {
				return "", ui.ErrChooseNeedsExe(name)
			}
			if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(opts) {
				return opts[n-1], nil
			}
		}
	}
}

func newInstall() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "install [setup] --name <name>",
		Short: "Run a setup program in its own prefix and register the installed app",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name, _ := cmd.Flags().GetString("name")
			exe, _ := cmd.Flags().GetString("exe")
			if len(args) == 0 && exe == "" {
				return ui.ErrInstallNeedsSetup()
			}
			d, err := newLaunchDeps(cmd)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				if err := install.SetExe(d, name, exe); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), ui.MsgInstallRegistered(name, exe))
				return nil
			}
			choose := chooser(name, cmd.InOrStdin(), cmd.ErrOrStderr())
			if exe != "" {
				choose = func([]string) (string, error) { return exe, nil }
			}
			runInstaller, _ := cmd.Flags().GetBool("run-installer")
			app, err := install.Run(cmd.Context(), d, args[0], name, choose, install.Options{RunInstaller: runInstaller})
			if err != nil {
				return err
			}
			if exe != "" && app.WinPath != exe {
				// An explicit --exe wins over the shortcut that was found.
				if err := install.SetExe(d, name, exe); err != nil {
					return err
				}
				app.WinPath = exe
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgInstallRegistered(app.Name, app.WinPath))
			return nil
		},
	}
	cmd.Flags().String("name", "", "name of the app and its prefix")
	cmd.Flags().String("exe", "", "Windows path of the program to start, for example C:\\Games\\game.exe")
	cmd.Flags().Bool("run-installer", false, "run the setup program in Wine, even for Inno Setup (GOG) installers")
	cmd.MarkFlagRequired("name")
	return cmd
}
