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
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/macapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steamapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// steamAppName is the name of the Mac app that `steam setup` writes to
// ~/Applications.
const steamAppName = "Steam (windoof)"

// steamAppDir returns ~/Applications.
func steamAppDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Applications"), nil
}

// steamAppPath returns the path of the Mac app.
func steamAppPath() (string, error) {
	dir, err := steamAppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, steamAppName+".app"), nil
}

// steamAppEnv returns the variables the Mac app exports: WINDOOF_HOME if it
// is set now, so the app uses the same data folder as this setup.
func steamAppEnv() map[string]string {
	if home := os.Getenv("WINDOOF_HOME"); home != "" {
		// The app does not start in the folder of this shell.
		if abs, err := filepath.Abs(home); err == nil {
			home = abs
		}
		return map[string]string{"WINDOOF_HOME": home}
	}
	return nil
}

// steamExePath returns the unix path of steam.exe in the Steam prefix.
func steamExePath(d launch.Deps) string {
	return filepath.Join(steamapp.Service{D: d}.SteamDir(), "steam.exe")
}

// newSteamService loads the index and builds the Steam service. Status
// lines and warnings go to stderr.
func newSteamService(cmd *cobra.Command) (steamapp.Service, error) {
	d, err := newLaunchDeps(cmd)
	if err != nil {
		return steamapp.Service{}, err
	}
	return steamapp.Service{D: d, Out: cmd.ErrOrStderr(), Warn: cmd.ErrOrStderr()}, nil
}

// steamExit turns the exit code of a game into the error main exits with.
func steamExit(code int, err error) error {
	if err != nil {
		return err
	}
	if code != 0 {
		return ExitError{Code: code}
	}
	return nil
}

// writeSteamList prints the installed games as a table, then the last fix
// changes of sync.
func writeSteamList(w io.Writer, games []steamapp.GameStatus, changes []prefix.SteamChange) error {
	if len(games) == 0 {
		fmt.Fprintln(w, ui.MsgSteamListEmpty)
	} else {
		tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, ui.MsgSteamListHeader)
		for _, g := range games {
			fix, start := "-", ui.MsgSteamStartSteam
			if g.FixID != "" {
				// Applied and index revision: a pending fix is visible.
				fix = ui.MsgSteamListFix(g.FixID, g.Applied, g.FixRev)
			}
			if g.NeedsRun {
				start = ui.MsgSteamStartRun
			}
			var notes []string
			if g.Anticheat != "" {
				notes = append(notes, ui.MsgSteamNoteAnticheat(g.Anticheat))
			}
			if g.D3DMetal {
				notes = append(notes, ui.MsgSteamNoteD3DMetal)
			}
			if g.Held > 0 {
				notes = append(notes, ui.MsgSteamNoteHeld(g.Held))
			}
			if g.GameFilesNote != "" {
				notes = append(notes, g.GameFilesNote)
			}
			note := "-"
			if len(notes) > 0 {
				note = strings.Join(notes, "; ")
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\n", g.App.AppID, g.App.Name, fix, start, note)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
	}
	if len(changes) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, ui.MsgSteamChangesHeader)
		// Newest first.
		for i := len(changes) - 1; i >= 0; i-- {
			c := changes[i]
			fmt.Fprintln(w, "  "+ui.MsgSteamChange(c.At, c.AppID, c.FixID, c.From, c.To))
		}
	}
	return nil
}

func newSteam() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "steam",
		Short: "Run Windows Steam in the shared prefix \"steam\"",
	}
	cmd.AddCommand(newSteamSetup(), newSteamOpen(), newSteamList(), newSteamRun(), newSteamSync(), newSteamStop())
	return cmd
}

func newSteamSetup() *cobra.Command {
	return &cobra.Command{
		Use: "setup", Short: "Install or repair Steam and create the Mac app", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := newSteamService(cmd)
			if err != nil {
				return err
			}
			if err := s.Setup(cmd.Context()); err != nil {
				return err
			}
			self, err := os.Executable()
			if err != nil {
				return err
			}
			dir, err := steamAppDir()
			if err != nil {
				return err
			}
			app, err := macapp.WriteEnv(dir, steamAppName, self, []string{"steam", "open"}, steamAppEnv(), nil)
			if err != nil {
				return err
			}
			// An unsigned app may still start; setup is done.
			if err := macapp.Sign(app); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), ui.MsgSteamAppSignWarn(err))
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgSteamAppCreated(app))
			return nil
		},
	}
}

func newSteamOpen() *cobra.Command {
	return &cobra.Command{
		Use: "open", Short: "Sync the fixes and start the Steam window (the Mac app runs this)", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := newSteamService(cmd)
			if err != nil {
				return err
			}
			// Ctrl-C ends Steam, the watcher and the locks.
			ctx, stop := installContext(cmd.Context())
			defer stop()
			return s.Open(ctx)
		},
	}
}

func newSteamList() *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List the installed Steam games with their fix status", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := newSteamService(cmd)
			if err != nil {
				return err
			}
			games, err := s.List(cmd.Context())
			if err != nil {
				return err
			}
			changes, err := s.Changes()
			if err != nil {
				return err
			}
			return writeSteamList(cmd.OutOrStdout(), games, changes)
		},
	}
}

func newSteamRun() *cobra.Command {
	return &cobra.Command{
		Use:   "run <appid|name> [-- args...]",
		Short: "Start an installed Steam game with all windoof fixes",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := newSteamService(cmd)
			if err != nil {
				return err
			}
			return steamExit(s.Run(cmd.Context(), args[0], args[1:]))
		},
	}
}

func newSteamSync() *cobra.Command {
	return &cobra.Command{
		Use: "sync", Short: "Apply the fixes of all installed Steam games now", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := newSteamService(cmd)
			if err != nil {
				return err
			}
			games, err := s.Sync(cmd.Context())
			if err != nil {
				return err
			}
			withFix := 0
			for _, g := range games {
				if g.FixID != "" {
					withFix++
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgSteamSynced(len(games), withFix))
			return nil
		},
	}
}

func newSteamStop() *cobra.Command {
	return &cobra.Command{
		Use: "stop", Short: "Quit Steam and all programs in the Steam prefix", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Stop works offline: it loads no index.
			d, err := newLocalDeps(cmd)
			if err != nil {
				return err
			}
			s := steamapp.Service{D: d, Out: cmd.ErrOrStderr(), Warn: cmd.ErrOrStderr()}
			return s.Stop(cmd.Context())
		},
	}
}
