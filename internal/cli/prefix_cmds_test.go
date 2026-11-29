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
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

type cliFixture struct {
	d   launch.Deps
	log string
}

func newCLIFixture(t *testing.T) *cliFixture {
	t.Helper()
	dir := t.TempDir()
	testutil.FakeRuntime(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "windoof-runtime.toml"), []byte("wow64_new = true\nbackends = [\"wined3d\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	layout := paths.Layout{Root: t.TempDir()}
	g := config.Global{DefaultRuntime: "path:" + dir}
	f := &cliFixture{log: filepath.Join(t.TempDir(), "wine.log")}
	t.Setenv("FAKEWINE_LOG", f.log)
	t.Setenv("FAKEWINE_EXIT", "")
	t.Setenv("FAKEWINE_ON_RUN", "")
	// rm steam looks for the Mac app in ~/Applications.
	t.Setenv("HOME", t.TempDir())
	f.d = launch.Deps{
		Layout: layout, Global: g,
		Runtimes: wdruntime.Store{Sources: []wdruntime.Source{wdruntime.PathSource{}}, Layout: layout, Global: g},
		Prefixes: prefix.Manager{Layout: layout, Version: "test"},
		Apps:     apps.Registry{Path: layout.Apps()},
	}
	return f
}

func (f *cliFixture) addPrefix(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(f.d.Layout.Prefix(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := f.d.Prefixes.Save(prefix.State{Name: name, Kind: "app", RuntimeID: f.d.Global.DefaultRuntime, WoW64New: true}); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePrefixAppFirst(t *testing.T) {
	f := newCLIFixture(t)
	f.addPrefix(t, "real")
	f.addPrefix(t, "other")
	// The app "other" lives in prefix "real": the app name wins.
	if err := f.d.Apps.Put(apps.App{Name: "other", Prefix: "real", WinPath: `C:\a.exe`}); err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"other": "real", "real": "real"} {
		got, err := resolvePrefix(f.d.Layout, in)
		if err != nil || got != want {
			t.Errorf("%s: got %q, err %v", in, got, err)
		}
	}
	if _, err := resolvePrefix(f.d.Layout, "nope"); err == nil {
		t.Error("unknown name: want error")
	}
	if _, err := resolvePrefix(f.d.Layout, "../x"); err == nil {
		t.Error("bad name: want error")
	}
}

func TestRemovePrefix(t *testing.T) {
	f := newCLIFixture(t)
	f.addPrefix(t, "gone")
	f.d.Apps.Put(apps.App{Name: "g", Prefix: "gone", WinPath: `C:\a.exe`})
	logs := f.d.Layout.Logs("gone")
	os.MkdirAll(logs, 0o755)
	os.WriteFile(filepath.Join(logs, "1.log"), []byte("x"), 0o644)
	ctx := context.Background()

	var out bytes.Buffer
	done, err := removePrefix(ctx, f.d, "gone", false, strings.NewReader("n\n"), &out)
	if err != nil || done || !f.d.Prefixes.Exists("gone") {
		t.Fatalf("declined: done %v err %v", done, err)
	}
	if !strings.Contains(out.String(), ui.PromptConfirmRemove("gone")) {
		t.Errorf("no prompt in %q", out.String())
	}
	if done, _ = removePrefix(ctx, f.d, "gone", false, strings.NewReader(""), &out); done {
		t.Error("EOF must count as no")
	}
	done, err = removePrefix(ctx, f.d, "gone", false, strings.NewReader("y\n"), &out)
	if err != nil || !done {
		t.Fatalf("confirmed: done %v err %v", done, err)
	}
	if f.d.Prefixes.Exists("gone") {
		t.Error("prefix still exists")
	}
	if _, ok, _ := f.d.Apps.Get("g"); ok {
		t.Error("app still registered")
	}
	if _, err := os.Stat(logs); err == nil {
		t.Error("logs still exist")
	}
	calls := testutil.ReadWineLog(t, f.log)
	if len(calls) != 1 || strings.Join(calls[0].Argv, " ") != "-k" {
		t.Errorf("wineserver calls: %v", calls)
	}
}

func TestRemovePrefixYesSkipsPrompt(t *testing.T) {
	f := newCLIFixture(t)
	f.addPrefix(t, "p")
	var out bytes.Buffer
	done, err := removePrefix(context.Background(), f.d, "p", true, strings.NewReader(""), &out)
	if err != nil || !done || out.Len() != 0 {
		t.Errorf("done %v err %v out %q", done, err, out.String())
	}
}

func TestWriteListAndLogs(t *testing.T) {
	f := newCLIFixture(t)
	var out bytes.Buffer
	if err := writeList(&out, f.d.Layout); err != nil || !strings.Contains(out.String(), ui.MsgListEmpty) {
		t.Fatalf("empty list: %q %v", out.String(), err)
	}
	f.addPrefix(t, "w3")
	f.d.Apps.Put(apps.App{Name: "w3", Prefix: "w3", WinPath: `C:\w3.exe`})
	out.Reset()
	if err := writeList(&out, f.d.Layout); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"NAME", "w3", "app", `w3=C:\w3.exe`, "path:"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("list lacks %q:\n%s", want, out.String())
		}
	}

	out.Reset()
	writeNewestLog(&out, f.d.Layout, "w3")
	if strings.TrimSpace(out.String()) != ui.MsgNoLogs {
		t.Errorf("no logs: %q", out.String())
	}
	logs := f.d.Layout.Logs("w3")
	os.MkdirAll(logs, 0o755)
	os.WriteFile(filepath.Join(logs, "20260101-100000.log"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(logs, "20260102-100000.log"), []byte("new"), 0o644)
	out.Reset()
	writeNewestLog(&out, f.d.Layout, "w3")
	if out.String() != "new" {
		t.Errorf("newest log: %q", out.String())
	}
}

func TestChooser(t *testing.T) {
	var out bytes.Buffer
	got, err := chooser(context.Background(), "x", strings.NewReader("9\nabc\n2\n"), &out)([]string{`C:\a.exe`, `C:\b.exe`})
	if err != nil || got != `C:\b.exe` {
		t.Errorf("got %q, err %v", got, err)
	}
	got, err = chooser(context.Background(), "x", strings.NewReader(`C:\p.exe`+"\n"), &out)(nil)
	if err != nil || got != `C:\p.exe` {
		t.Errorf("path: got %q, err %v", got, err)
	}
	for _, opts := range [][]string{nil, {"a", "b"}} {
		if _, err := chooser(context.Background(), "x", strings.NewReader(""), &out)(opts); err == nil || !strings.Contains(err.Error(), "--exe") {
			t.Errorf("EOF with %v: err %v", opts, err)
		}
	}
}

func TestChooserStopsWhenContextEnds(t *testing.T) {
	// The reader never answers, like a terminal where the user presses Ctrl-C.
	r, w := io.Pipe()
	defer w.Close()
	for _, opts := range [][]string{nil, {"a", "b"}} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var out bytes.Buffer
		if _, err := chooser(ctx, "x", r, &out)(opts); !errors.Is(err, context.Canceled) {
			t.Errorf("with %v: err %v, want canceled", opts, err)
		}
	}
}

func TestStopOnDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	called := make(chan struct{})
	stopOnDone(ctx, func() { close(called) })
	select {
	case <-called:
		t.Fatal("stop was called before ctx ended")
	case <-time.After(20 * time.Millisecond):
	}
	cancel()
	select {
	case <-called:
	case <-time.After(5 * time.Second):
		t.Fatal("stop was not called after ctx ended")
	}
}

func TestInstallContextStopsOnSignal(t *testing.T) {
	ctx, stop := installContext(context.Background())
	defer stop()
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("ctx did not end on SIGINT")
	}
}

func TestInstallError(t *testing.T) {
	err := installError(fmt.Errorf("unpack: %w", context.Canceled))
	if !errors.Is(err, ui.ErrInstallCancelled()) || strings.Contains(err.Error(), "context canceled") {
		t.Errorf("cancel: %v", err)
	}
	other := errors.New("other")
	if got := installError(other); got != other {
		t.Errorf("other error changed: %v", got)
	}
	if installError(nil) != nil {
		t.Error("nil changed")
	}
}
