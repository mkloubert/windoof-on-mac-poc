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
	"os"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func newSetupGPTK() *cobra.Command {
	return &cobra.Command{
		Use:   "setup-gptk [path]",
		Short: "Import D3DMetal from the Game Porting Toolkit",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if runtime.GOOS != "darwin" {
				return ui.ErrGPTKDarwinOnly()
			}
			e, err := loadIndex(cmd.Context(), false)
			if err != nil {
				return err
			}
			if e.Warn != "" {
				cmd.PrintErrln(e.Warn)
			}
			store := component.Store{
				Layout: e.Layout, Index: e.Index,
				Fetcher: download.Fetcher{Client: http.DefaultClient, CacheDir: e.Layout.Cache(), Progress: cmd.ErrOrStderr()},
			}
			var src string
			if len(args) == 1 {
				src = args[0]
			} else if found := component.SearchGPTK(); len(found) > 0 {
				src = found[0]
			} else {
				return ui.ErrGPTKNotFound()
			}
			if strings.HasSuffix(strings.ToLower(src), ".dmg") {
				mnt, detach, err := component.MountDMG(src)
				if err != nil {
					return err
				}
				defer detach()
				src = mnt
			} else if _, err := os.Stat(src); err != nil {
				return err
			}
			c, err := store.ImportGPTK(src)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgGPTKImported(c.Manifest.Version, c.Dir))
			return nil
		},
	}
}
