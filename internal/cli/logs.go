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
	"slices"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// writeNewestLog copies the newest log of a prefix to w. Log files are named
// after their start time, so the last name in sort order is the newest.
func writeNewestLog(w io.Writer, layout paths.Layout, name string) error {
	logs, err := filepath.Glob(filepath.Join(layout.Logs(name), "*.log"))
	if err != nil {
		return err
	}
	if len(logs) == 0 {
		fmt.Fprintln(w, ui.MsgNoLogs)
		return nil
	}
	f, err := os.Open(slices.Max(logs))
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

func newLogs() *cobra.Command {
	return &cobra.Command{
		Use: "logs <name>", Short: "Show the newest log of a prefix", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			layout, err := paths.Default()
			if err != nil {
				return err
			}
			name, err := resolvePrefix(layout, args[0])
			if err != nil {
				return err
			}
			return writeNewestLog(cmd.OutOrStdout(), layout, name)
		},
	}
}
