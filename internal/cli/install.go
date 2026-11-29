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
	"os/signal"
	"strconv"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/install"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// chooser asks the user on the terminal which program to register. When ctx
// ends while it waits for an answer, it returns the error of ctx.
func chooser(ctx context.Context, name string, in io.Reader, out io.Writer) func(opts []string) (string, error) {
	r := bufio.NewReader(in)
	read := func() (string, error) {
		type answer struct {
			line string
			err  error
		}
		ch := make(chan answer, 1)
		go func() {
			line, err := readLine(r)
			ch <- answer{line, err}
		}()
		select {
		case a := <-ch:
			return a.line, a.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return func(opts []string) (string, error) {
		if len(opts) == 0 {
			fmt.Fprintln(out, ui.MsgInstallChooseNone())
			fmt.Fprint(out, ui.MsgInstallAskPath())
			line, err := read()
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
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
			line, err := read()
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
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
			// Ctrl-C stops the setup or innoextract, and the cleanup runs.
			// This is only for install: a stop in `run` would kill the game.
			ctx, stop := installContext(cmd.Context())
			defer stop()
			choose := chooser(ctx, name, cmd.InOrStdin(), cmd.ErrOrStderr())
			runInstaller, _ := cmd.Flags().GetBool("run-installer")
			// An explicit --exe wins over the program that was found.
			app, err := install.Run(ctx, d, args[0], name, choose, install.Options{RunInstaller: runInstaller, Exe: exe})
			if err != nil {
				return installError(err)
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

// installContext returns a context that ends on Ctrl-C or SIGTERM. After the
// first signal the normal signal handling is back, so a second Ctrl-C kills
// windoof even when the cleanup hangs. Call stop when the command ends.
func installContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	stopOnDone(ctx, stop)
	return ctx, stop
}

// stopOnDone calls stop once ctx ends. The goroutine ends with ctx.
func stopOnDone(ctx context.Context, stop func()) {
	go func() {
		<-ctx.Done()
		stop()
	}()
}

// installError replaces the error of a stopped install with a short text.
func installError(err error) error {
	if errors.Is(err, context.Canceled) {
		return ui.ErrInstallCancelled()
	}
	return err
}
