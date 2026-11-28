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
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

func newStore(cmd *cobra.Command, e env) wdruntime.Store {
	fetcher := download.Fetcher{Client: http.DefaultClient, CacheDir: e.Layout.Cache(), Progress: cmd.ErrOrStderr()}
	return wdruntime.Store{
		Sources: []wdruntime.Source{
			wdruntime.IndexSource{Index: e.Index, Layout: e.Layout, Fetcher: fetcher},
			wdruntime.PathSource{},
		},
		Layout: e.Layout, Global: e.Global, Index: e.Index,
	}
}

func loadRuntimeEnv(cmd *cobra.Command) (env, wdruntime.Store, error) {
	e, err := loadIndex(cmd.Context(), false)
	if err != nil {
		return env{}, wdruntime.Store{}, err
	}
	if e.Warn != "" {
		cmd.PrintErrln(e.Warn)
	}
	return e, newStore(cmd, e), nil
}

// useRuntime makes spec the default runtime for new prefixes and returns the
// ID it saved. A path: spec must point to a usable runtime; its ID is the
// cleaned path.
func useRuntime(ctx context.Context, e env, store wdruntime.Store, spec string) (string, error) {
	id := spec
	if strings.HasPrefix(spec, "path:") {
		rt, _, err := wdruntime.PathSource{}.Resolve(ctx, spec)
		if err != nil {
			return "", err
		}
		id = rt.ID
	} else if _, ok := e.Index.Runtime(id); !ok {
		if _, err := store.Load(id); err != nil {
			return "", ui.ErrRuntimeUnknown(id)
		}
	}
	e.Global.DefaultRuntime = id
	if err := config.SaveGlobal(e.Layout.Config(), e.Global); err != nil {
		return "", err
	}
	return id, nil
}

func newRuntime() *cobra.Command {
	cmd := &cobra.Command{Use: "runtime", Short: "Manage Wine runtimes"}

	cmd.AddCommand(&cobra.Command{
		Use: "list", Short: "List runtimes", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			e, store, err := loadRuntimeEnv(cmd)
			if err != nil {
				return err
			}
			installed, err := store.Installed()
			if err != nil {
				return err
			}
			def := e.Global.DefaultRuntime
			if def == "" {
				if m, ok := e.Index.DefaultRuntime(); ok {
					def = m.ID
				}
			}
			tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, ui.MsgRuntimeListHeader)
			show := func(id string, rosetta bool) {
				var inst, d, ros string
				if slices.Contains(installed, id) {
					inst = ui.MsgInstalledMark
				}
				if id == def {
					d = ui.MsgDefaultMark
				}
				if rosetta {
					ros = ui.MsgYes
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", id, inst, d, ros)
			}
			listed := map[string]bool{}
			for _, m := range e.Index.Runtimes {
				listed[m.ID] = true
				show(m.ID, m.Caps.RequiresRosetta)
			}
			for _, id := range installed {
				if !listed[id] {
					rt, err := store.Load(id)
					show(id, err == nil && rt.Caps.RequiresRosetta)
				}
			}
			return tw.Flush()
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use: "install <id>", Short: "Install a runtime", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			_, store, err := loadRuntimeEnv(cmd)
			if err != nil {
				return err
			}
			if _, err := store.Ensure(cmd.Context(), args[0]); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgRuntimeInstalled(args[0]))
			return nil
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use: "use <id>", Short: "Set the default runtime for new prefixes", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, store, err := loadRuntimeEnv(cmd)
			if err != nil {
				return err
			}
			id, err := useRuntime(cmd.Context(), e, store, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgRuntimeDefault(id))
			return nil
		},
	})

	rm := &cobra.Command{
		Use: "rm <id>", Short: "Remove an installed runtime", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			e, store, err := loadRuntimeEnv(cmd)
			if err != nil {
				return err
			}
			states, err := prefix.Manager{Layout: e.Layout}.List()
			if err != nil {
				return err
			}
			var inUse []string
			for _, st := range states {
				if st.RuntimeID == args[0] {
					inUse = append(inUse, st.Name)
				}
			}
			force, _ := cmd.Flags().GetBool("force")
			if err := store.Remove(args[0], inUse, force); err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), ui.MsgRuntimeRemoved(args[0]))
			return nil
		},
	}
	rm.Flags().Bool("force", false, "remove even if prefixes use the runtime")
	cmd.AddCommand(rm)
	return cmd
}
