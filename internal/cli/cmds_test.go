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
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

// runRoot runs the windoof command line with args and returns stdout and stderr.
func runRoot(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	root := NewRoot("test")
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetIn(strings.NewReader(""))
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

// noIndex makes every index load fail: there is no public key.
func noIndex(t *testing.T, home string) {
	t.Setenv("WINDOOF_HOME", home)
	t.Setenv("WINDOOF_INDEX_PUBKEY", "")
	t.Setenv("WINDOOF_INDEX_URL", "http://127.0.0.1:1/index.tar.gz")
}

func TestLocalCommandsNeedNoIndex(t *testing.T) {
	f := newCLIFixture(t)
	f.addPrefix(t, "p")
	noIndex(t, f.d.Layout.Root)
	for _, args := range [][]string{{"kill", "nope"}, {"rm", "-y", "nope"}, {"shell", "nope"}} {
		if _, _, err := runRoot(t, args...); err == nil || err.Error() != ui.ErrNameNotFound("nope").Error() {
			t.Errorf("%v: err %v", args, err)
		}
	}
	out, _, err := runRoot(t, "kill", "p")
	if err != nil || !strings.Contains(out, ui.MsgKilled("p")) {
		t.Errorf("kill p: out %q, err %v", out, err)
	}
	if _, _, err := runRoot(t, "shell", "p", "regedit"); err != nil {
		t.Errorf("shell p: %v", err)
	}
	out, _, err = runRoot(t, "rm", "-y", "p")
	if err != nil || !strings.Contains(out, ui.MsgRemoved("p")) || f.d.Prefixes.Exists("p") {
		t.Errorf("rm p: out %q, err %v", out, err)
	}
}

// captureStd runs fn with os.Stdout and os.Stderr sent to files and returns
// what was written to them. Cobra writes to them when no writer is set.
func captureStd(t *testing.T, fn func()) (string, string) {
	t.Helper()
	dir := t.TempDir()
	outF, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	errF, err := os.Create(filepath.Join(dir, "err"))
	if err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outF, errF
	fn()
	os.Stdout, os.Stderr = oldOut, oldErr
	outF.Close()
	errF.Close()
	o, _ := os.ReadFile(outF.Name())
	e, _ := os.ReadFile(errF.Name())
	return string(o), string(e)
}

func TestDoctorPrintsToStdout(t *testing.T) {
	noIndex(t, t.TempDir())
	out, errOut := captureStd(t, func() {
		root := NewRoot("test")
		root.SetArgs([]string{"doctor"})
		root.ExecuteContext(context.Background())
	})
	if !strings.Contains(out, ui.DoctorNameMacOS+":") || !strings.Contains(out, ui.DoctorNameSteam+":") {
		t.Errorf("stdout %q", out)
	}
	if strings.Contains(errOut, ui.DoctorNameMacOS+":") || !strings.Contains(errOut, "warning:") {
		t.Errorf("stderr %q", errOut)
	}
}

func TestRemovePrefixRefusesWhileRunning(t *testing.T) {
	f := newCLIFixture(t)
	f.addPrefix(t, "p")
	done, err := f.d.Prefixes.MarkRunning("p")
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	var out bytes.Buffer
	if _, err := removePrefix(context.Background(), f.d, "p", true, strings.NewReader(""), &out); !errors.Is(err, ui.ErrPrefixRunning) {
		t.Fatalf("err %v", err)
	}
	if !f.d.Prefixes.Exists("p") {
		t.Error("prefix removed")
	}
}

type recordDeps struct{ verbs []string }

func (r *recordDeps) Install(_ context.Context, verb string, st *prefix.State, w wine.Env) error {
	if err := w.Command(context.Background(), "verb-"+verb).Run(); err != nil {
		return ui.ErrDepStep(verb, "wine", err)
	}
	r.verbs = append(r.verbs, verb)
	st.Deps = append(st.Deps, verb)
	return nil
}

func TestInstallDepsPathRuntime(t *testing.T) {
	f := newCLIFixture(t)
	f.addPrefix(t, "p") // uses a path: runtime
	rec := &recordDeps{}
	f.d.DepInstaller = rec
	var out bytes.Buffer
	if err := installDeps(context.Background(), f.d, "p", []string{"vcrun2022"}, &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rec.verbs, []string{"vcrun2022"}) || !strings.Contains(out.String(), ui.MsgDepInstalled("vcrun2022")) {
		t.Errorf("verbs %v, out %q", rec.verbs, out.String())
	}
	if st, _ := f.d.Prefixes.Load("p"); !slices.Equal(st.Deps, []string{"vcrun2022"}) {
		t.Errorf("deps %v", st.Deps)
	}
	// A failing step names the log, which has the output of the step.
	t.Setenv("FAKEWINE_EXIT", "1")
	t.Setenv("FAKEWINE_STDERR", "installer trouble")
	err := installDeps(context.Background(), f.d, "p", []string{"d3dx9"}, &out)
	logs, _ := filepath.Glob(filepath.Join(f.d.Layout.Logs("p"), "*.log"))
	if err == nil || len(logs) == 0 || !strings.Contains(err.Error(), filepath.Dir(logs[0])) {
		t.Fatalf("err %v, logs %v", err, logs)
	}
	var found bool
	for _, l := range logs {
		if b, _ := os.ReadFile(l); strings.Contains(string(b), "installer trouble") {
			found = true
		}
	}
	if !found {
		t.Error("log lacks the output of the step")
	}
}

func TestUseRuntimeAcceptsPath(t *testing.T) {
	f := newCLIFixture(t)
	dir := strings.TrimPrefix(f.d.Global.DefaultRuntime, "path:")
	e := env{Layout: f.d.Layout, Index: &index.Index{}}
	store := wdruntime.Store{Layout: f.d.Layout}
	id, err := useRuntime(context.Background(), e, store, "path:"+dir+"/")
	if err != nil || id != "path:"+filepath.Clean(dir) {
		t.Fatalf("id %q, err %v", id, err)
	}
	g, err := config.LoadGlobal(f.d.Layout.Config())
	if err != nil || g.DefaultRuntime != id {
		t.Errorf("saved %q, err %v", g.DefaultRuntime, err)
	}
	if _, err := useRuntime(context.Background(), e, store, "path:"+t.TempDir()); err == nil {
		t.Error("a folder without bin/wine was accepted")
	}
	if _, err := useRuntime(context.Background(), e, store, "nope"); err == nil {
		t.Error("unknown id accepted")
	}
}
