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
	"net/http"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/doctor"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steamapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

var levelSymbols = map[doctor.Level]string{doctor.OK: "✓", doctor.Warn: "!", doctor.Fail: "✗"}

func newDoctor() *cobra.Command {
	return &cobra.Command{
		Use: "doctor", Short: "Check the system for what windoof needs", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, err := loadIndex(cmd.Context(), false)
			if err != nil {
				// Doctor must work without an index (for example offline).
				cmd.PrintErrln(ui.DoctorIndexUnavailable(err))
				layout, lerr := paths.Default()
				if lerr != nil {
					return lerr
				}
				g, _ := config.LoadGlobal(layout.Config())
				e = env{Layout: layout, Global: g}
			} else if e.Warn != "" {
				cmd.PrintErrln(e.Warn)
			}
			comps := component.Store{
				Layout: e.Layout, Index: e.Index,
				Fetcher: download.Fetcher{Client: http.DefaultClient, CacheDir: e.Layout.Cache(), Progress: cmd.ErrOrStderr()},
			}
			failed := 0
			checks := doctor.Run(doctor.NewSystem(), e.Layout, e.Index, newStore(cmd, e), comps)
			app, _ := steamAppPath()
			checks = append(checks, doctor.CheckSteam(e.Layout, doctor.SteamPaths{
				Prefix: steamapp.PrefixName,
				Exe:    steamExePath(launch.Deps{Layout: e.Layout}),
				App:    app,
				Index:  e.Index,
			}))
			for _, c := range checks {
				fmt.Fprintf(cmd.OutOrStdout(), "%s %s: %s\n", levelSymbols[c.Level], c.Name, c.Detail)
				if c.Fix != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "    %s\n", c.Fix)
				}
				if c.Level == doctor.Fail {
					failed++
				}
			}
			if failed > 0 {
				return ui.DoctorFailed(failed)
			}
			return nil
		},
	}
}
