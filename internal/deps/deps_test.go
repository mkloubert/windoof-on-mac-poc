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

package deps_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/deps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
	"github.com/mkloubert/windoof-on-mac-poc/internal/wine"
)

type fixture struct {
	t     *testing.T
	srv   *httptest.Server
	files map[string][]byte
	log   string
	w     wine.Env
	inst  deps.Installer
	tmp   string
}

func newFixture(t *testing.T, list []index.DepManifest) *fixture {
	t.Helper()
	f := &fixture{t: t, files: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		data, ok := f.files[r.URL.Path]
		if !ok {
			http.NotFound(rw, r)
			return
		}
		rw.Write(data)
	}))
	t.Cleanup(f.srv.Close)
	dir := t.TempDir()
	f.log = filepath.Join(dir, "wine.log")
	t.Setenv("FAKEWINE_LOG", f.log)
	f.tmp = filepath.Join(dir, "tmp")
	if err := os.MkdirAll(f.tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	rt := testutil.FakeRuntime(t, filepath.Join(dir, "rt"))
	f.w = wine.Env{Runtime: rt, Prefix: filepath.Join(dir, "pfx")}
	f.inst = deps.Installer{
		Index:    &index.Index{DepList: list},
		Fetcher:  download.Fetcher{Client: f.srv.Client(), CacheDir: filepath.Join(dir, "cache")},
		LookPath: func(string) (string, error) { return "", errors.New("not found") },
		TmpDir:   f.tmp,
	}
	return f
}

// serve publishes data and returns its URL and SHA-256.
func (f *fixture) serve(path string, data []byte) (string, string) {
	f.files[path] = data
	sum := sha256.Sum256(data)
	return f.srv.URL + path, hex.EncodeToString(sum[:])
}

func (f *fixture) calls() [][]string {
	if _, err := os.Stat(f.log); err != nil {
		return nil
	}
	var out [][]string
	for _, c := range testutil.ReadWineLog(f.t, f.log) {
		out = append(out, c.Argv)
	}
	return out
}

func TestInstallExeVerb(t *testing.T) {
	f := newFixture(t, nil)
	var list []index.DepManifest
	for _, arch := range []string{"x64", "x86"} {
		url, sha := f.serve("/vc_"+arch+".exe", []byte("exe "+arch))
		list = append(list, index.DepManifest{Verb: "vcrun2022", URL: url, SHA256: sha, Kind: "exe",
			Args: []string{"/install", "/quiet", "/norestart"}})
	}
	f.inst.Index.DepList = list
	st := &prefix.State{}
	if err := f.inst.Install(context.Background(), "vcrun2022", st, f.w); err != nil {
		t.Fatal(err)
	}
	calls := f.calls()
	if len(calls) != 3 {
		t.Fatalf("calls: %v", calls)
	}
	for i := 0; i < 2; i++ {
		c := calls[i]
		if len(c) != 4 || !filepath.IsAbs(c[0]) || strings.Join(c[1:], " ") != "/install /quiet /norestart" {
			t.Errorf("call %d: %v", i, c)
		}
	}
	if !slices.Equal(calls[2], []string{"-w"}) {
		t.Errorf("last call: %v", calls[2])
	}
	if !slices.Equal(st.Deps, []string{"vcrun2022"}) {
		t.Errorf("deps: %v", st.Deps)
	}
}

func TestInstallSkipsKnown(t *testing.T) {
	f := newFixture(t, nil)
	st := &prefix.State{Deps: []string{"vcrun2022"}}
	if err := f.inst.Install(context.Background(), "vcrun2022", st, f.w); err != nil {
		t.Fatal(err)
	}
	if len(f.calls()) != 0 || len(st.Deps) != 1 {
		t.Errorf("calls %v deps %v", f.calls(), st.Deps)
	}
}

func TestInstallMSI(t *testing.T) {
	f := newFixture(t, nil)
	url, sha := f.serve("/x.msi", []byte("msi"))
	f.inst.Index.DepList = []index.DepManifest{{Verb: "m", URL: url, SHA256: sha, Kind: "msi"}}
	st := &prefix.State{}
	if err := f.inst.Install(context.Background(), "m", st, f.w); err != nil {
		t.Fatal(err)
	}
	c := f.calls()[0]
	if len(c) != 4 || c[0] != "msiexec" || c[1] != "/i" || c[3] != "/qn" ||
		!strings.HasPrefix(c[2], wine.ZPath(f.tmp)) || !strings.HasSuffix(c[2], `\x.msi`) {
		t.Errorf("got %v", c)
	}
	if left, _ := os.ReadDir(f.tmp); len(left) != 0 {
		t.Errorf("temp dir not cleaned: %v", left)
	}
}

func TestInstallKeepsFileExtension(t *testing.T) {
	f := newFixture(t, nil)
	exeURL, exeSHA := f.serve("/dl/vc_redist.x64.exe", []byte("exe"))
	rawURL, rawSHA := f.serve("/download", []byte("raw"))
	msiURL, msiSHA := f.serve("/get", []byte("msi"))
	f.inst.Index.DepList = []index.DepManifest{
		{Verb: "v", URL: exeURL + "?x=1", SHA256: exeSHA, Kind: "exe"},
		{Verb: "v", URL: rawURL, SHA256: rawSHA, Kind: "exe"},
		{Verb: "v", URL: msiURL, SHA256: msiSHA, Kind: "msi"},
	}
	if err := f.inst.Install(context.Background(), "v", &prefix.State{}, f.w); err != nil {
		t.Fatal(err)
	}
	calls := f.calls()
	if len(calls) != 4 {
		t.Fatalf("calls %v", calls)
	}
	if filepath.Base(calls[0][0]) != "vc_redist.x64.exe" || !strings.HasPrefix(calls[0][0], f.tmp) {
		t.Errorf("exe: %v", calls[0])
	}
	if filepath.Base(calls[1][0]) != "v.exe" {
		t.Errorf("fallback exe: %v", calls[1])
	}
	if !strings.HasSuffix(calls[2][2], `\v.msi`) {
		t.Errorf("fallback msi: %v", calls[2])
	}
}

func zipOf(t *testing.T, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte("setup"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestInstallExtract(t *testing.T) {
	f := newFixture(t, nil)
	url, sha := f.serve("/dx.zip", zipOf(t, "DXSETUP.exe"))
	f.inst.Index.DepList = []index.DepManifest{{Verb: "d3dx9", URL: url, SHA256: sha, Kind: "exe",
		Extract: true, Run: "DXSETUP.exe", Args: []string{"/silent"}}}
	st := &prefix.State{}
	if err := f.inst.Install(context.Background(), "d3dx9", st, f.w); err != nil {
		t.Fatal(err)
	}
	c := f.calls()[0]
	if len(c) != 2 || filepath.Base(c[0]) != "DXSETUP.exe" || !strings.HasPrefix(c[0], f.tmp) || c[1] != "/silent" {
		t.Errorf("call: %v", c)
	}
	if left, _ := os.ReadDir(f.tmp); len(left) != 0 {
		t.Errorf("temp dir not cleaned: %v", left)
	}
}

func TestInstallSelfExtractThenRun(t *testing.T) {
	f := newFixture(t, nil)
	url, sha := f.serve("/directx_Jun2010_redist.exe", []byte("MZ"))
	f.inst.Index.DepList = []index.DepManifest{{Verb: "d3dx9", URL: url, SHA256: sha, Kind: "exe",
		UnpackArgs: []string{"/Q", "/T:{dir}"}, Run: "DXSETUP.exe", Args: []string{"/silent"}}}
	st := &prefix.State{}
	if err := f.inst.Install(context.Background(), "d3dx9", st, f.w); err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, c := range f.calls() {
		if !slices.Equal(c, []string{"-w"}) { // wineserver -w
			calls = append(calls, c)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("want 2 calls, got %v", calls)
	}
	unpack, run := calls[0], calls[1]
	if len(unpack) != 3 || filepath.Base(unpack[0]) != "directx_Jun2010_redist.exe" || unpack[1] != "/Q" ||
		!strings.HasPrefix(unpack[2], `/T:Z:\`) {
		t.Errorf("unpack call: %v", unpack)
	}
	if len(run) != 2 || filepath.Base(run[0]) != "DXSETUP.exe" || !strings.HasPrefix(run[0], f.tmp) || run[1] != "/silent" {
		t.Errorf("run call: %v", run)
	}
	// The unpack folder in the /T: argument is the folder the second call runs from.
	if got, want := unpack[2][len("/T:"):], wine.ZPath(filepath.Dir(run[0])); got != want {
		t.Errorf("unpack dir %q, run dir %q", got, want)
	}
	if !slices.Equal(st.Deps, []string{"d3dx9"}) {
		t.Errorf("deps: %v", st.Deps)
	}
	if left, _ := os.ReadDir(f.tmp); len(left) != 0 {
		t.Errorf("temp dir not cleaned: %v", left)
	}
}

func TestInstallSelfExtractRejectsBadRun(t *testing.T) {
	for _, run := range []string{"", "../evil.exe", "/bin/sh", "a/../../x", `..\evil.exe`, `C:\x.exe`} {
		f := newFixture(t, nil)
		url, sha := f.serve("/dx.exe", []byte("MZ"))
		f.inst.Index.DepList = []index.DepManifest{{Verb: "d", URL: url, SHA256: sha, Kind: "exe",
			UnpackArgs: []string{"/Q", "/T:{dir}"}, Run: run}}
		st := &prefix.State{}
		if err := f.inst.Install(context.Background(), "d", st, f.w); err == nil {
			t.Errorf("run %q: want error", run)
		}
		if len(f.calls()) != 0 || len(st.Deps) != 0 {
			t.Errorf("run %q: calls %v deps %v", run, f.calls(), st.Deps)
		}
	}
}

func TestInstallRejectsBadRun(t *testing.T) {
	for _, run := range []string{"../evil.exe", "/bin/sh", "a/../../x"} {
		f := newFixture(t, nil)
		url, sha := f.serve("/dx.zip", zipOf(t, "DXSETUP.exe"))
		f.inst.Index.DepList = []index.DepManifest{{Verb: "d", URL: url, SHA256: sha, Kind: "exe", Extract: true, Run: run}}
		st := &prefix.State{}
		if err := f.inst.Install(context.Background(), "d", st, f.w); err == nil {
			t.Errorf("run %q: want error", run)
		}
		if len(f.calls()) != 0 || len(st.Deps) != 0 {
			t.Errorf("run %q: calls %v deps %v", run, f.calls(), st.Deps)
		}
		if left, _ := os.ReadDir(f.tmp); len(left) != 0 {
			t.Errorf("run %q: temp dir not cleaned", run)
		}
	}
}

func TestInstallStopsOnFailure(t *testing.T) {
	f := newFixture(t, nil)
	var list []index.DepManifest
	for _, n := range []string{"a", "b"} {
		url, sha := f.serve("/"+n, []byte(n))
		list = append(list, index.DepManifest{Verb: "v", URL: url, SHA256: sha, Kind: "exe"})
	}
	f.inst.Index.DepList = list
	t.Setenv("FAKEWINE_EXIT", "1")
	st := &prefix.State{}
	err := f.inst.Install(context.Background(), "v", st, f.w)
	if err == nil || !strings.Contains(err.Error(), "v") {
		t.Fatalf("err: %v", err)
	}
	if len(f.calls()) != 1 || len(st.Deps) != 0 {
		t.Errorf("calls %v deps %v", f.calls(), st.Deps)
	}
}

func TestInstallWinetricksFallback(t *testing.T) {
	f := newFixture(t, nil)
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	script := "#!/bin/sh\necho \"$@\" > " + out + "\necho \"$WINE|$WINESERVER|$WINEPREFIX\" >> " + out + "\n"
	bin := filepath.Join(dir, "winetricks")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	f.inst.LookPath = func(name string) (string, error) {
		if name != "winetricks" {
			t.Errorf("looked up %q", name)
		}
		return bin, nil
	}
	st := &prefix.State{}
	if err := f.inst.Install(context.Background(), "foo", st, f.w); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := "-q foo\n" + f.w.Runtime.Wine() + "|" + f.w.Runtime.Wineserver() + "|" + f.w.Prefix + "\n"
	if string(data) != want {
		t.Errorf("got %q, want %q", data, want)
	}
	if !slices.Equal(st.Deps, []string{"foo"}) {
		t.Errorf("deps: %v", st.Deps)
	}
}

func TestInstallUnknownVerb(t *testing.T) {
	f := newFixture(t, nil)
	st := &prefix.State{}
	err := f.inst.Install(context.Background(), "nope", st, f.w)
	if !errors.Is(err, ui.ErrUnknownVerb) {
		t.Fatalf("err: %v", err)
	}
	if len(st.Deps) != 0 {
		t.Errorf("deps: %v", st.Deps)
	}
}

func TestInstallerSuccessExitCodes(t *testing.T) {
	for code, ok := range map[string]bool{"3010": true, "1638": true, "5": false} {
		f := newFixture(t, nil)
		url, sha := f.serve("/vc.exe", []byte("exe"))
		f.inst.Index.DepList = []index.DepManifest{{Verb: "vcrun2022", URL: url, SHA256: sha, Kind: "exe"}}
		t.Setenv("FAKEWINE_EXE_EXIT", code)
		err := f.inst.Install(context.Background(), "vcrun2022", &prefix.State{}, f.w)
		if (err == nil) != ok {
			t.Errorf("exit %s: err %v", code, err)
		}
	}
}

func TestInstallBoundedServerWait(t *testing.T) {
	f := newFixture(t, nil)
	url, sha := f.serve("/d3dx9.exe", []byte("exe"))
	f.inst.Index.DepList = []index.DepManifest{{Verb: "d3dx9", URL: url, SHA256: sha, Kind: "exe"}}
	// Steam runs: `wineserver -w` does not end.
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && sleep 3`)
	var log bytes.Buffer
	w := f.w
	w.Log = &log
	inst := f.inst.WithServerWait(100 * time.Millisecond)
	st := &prefix.State{}
	start := time.Now()
	if err := inst.Install(context.Background(), "d3dx9", st, w); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Error("install did not stop waiting")
	}
	if !slices.Equal(st.Deps, []string{"d3dx9"}) {
		t.Errorf("deps %v", st.Deps)
	}
	if !strings.Contains(log.String(), ui.MsgDepServerWaitTimeout("d3dx9", 100*time.Millisecond)) {
		t.Errorf("log %q", log.String())
	}
}

func TestInstallBoundedWaitFailedInstaller(t *testing.T) {
	f := newFixture(t, nil)
	url, sha := f.serve("/d3dx9.exe", []byte("exe"))
	f.inst.Index.DepList = []index.DepManifest{{Verb: "d3dx9", URL: url, SHA256: sha, Kind: "exe"}}
	t.Setenv("FAKEWINE_EXE_EXIT", "2")
	st := &prefix.State{}
	if err := f.inst.WithServerWait(100*time.Millisecond).Install(context.Background(), "d3dx9", st, f.w); err == nil || len(st.Deps) != 0 {
		t.Errorf("err %v deps %v", err, st.Deps)
	}
}

func TestInstallUnboundedWaitByDefault(t *testing.T) {
	f := newFixture(t, nil)
	url, sha := f.serve("/d3dx9.exe", []byte("exe"))
	f.inst.Index.DepList = []index.DepManifest{{Verb: "d3dx9", URL: url, SHA256: sha, Kind: "exe"}}
	// Without a bound, the install waits for wineserver -w to end.
	t.Setenv("FAKEWINE_ON_SERVER", `[ "$1" = -w ] && sleep 0.3`)
	start := time.Now()
	if err := f.inst.Install(context.Background(), "d3dx9", &prefix.State{}, f.w); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 300*time.Millisecond {
		t.Error("install did not wait for wineserver")
	}
}
