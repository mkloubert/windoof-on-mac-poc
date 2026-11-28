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
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const lastUsedFormat = "2006-01-02 15:04"

// writeList prints one line per prefix.
func writeList(w io.Writer, layout paths.Layout) error {
	states, err := prefix.Manager{Layout: layout}.List()
	if err != nil {
		return err
	}
	if len(states) == 0 {
		fmt.Fprintln(w, ui.MsgListEmpty)
		return nil
	}
	list, err := apps.Registry{Path: layout.Apps()}.List()
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, ui.MsgListHeader)
	for _, st := range states {
		last := "-"
		if !st.LastUsed.IsZero() {
			last = st.LastUsed.Local().Format(lastUsedFormat)
		}
		var exes []string
		for _, a := range list {
			if a.Prefix == st.Name {
				exes = append(exes, a.Name+"="+a.WinPath)
			}
		}
		exe := "-"
		if len(exes) > 0 {
			exe = strings.Join(exes, ", ")
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", st.Name, st.Kind, st.RuntimeID, last, exe)
	}
	return tw.Flush()
}

func newList() *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List prefixes and installed apps", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			layout, err := paths.Default()
			if err != nil {
				return err
			}
			return writeList(cmd.OutOrStdout(), layout)
		},
	}
}
