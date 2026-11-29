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

package steamapp_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkloubert/windoof-on-mac-poc/internal/apps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/component"
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/deps"
	"github.com/mkloubert/windoof-on-mac-poc/internal/download"
	"github.com/mkloubert/windoof-on-mac-poc/internal/fixes"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/launch"
	"github.com/mkloubert/windoof-on-mac-poc/internal/paths"
	"github.com/mkloubert/windoof-on-mac-poc/internal/prefix"
	wdruntime "github.com/mkloubert/windoof-on-mac-poc/internal/runtime"
	"github.com/mkloubert/windoof-on-mac-poc/internal/steamapp"
	"github.com/mkloubert/windoof-on-mac-poc/internal/testutil"
)

const steamRegKey = `HKEY_CURRENT_USER\Software\Valve\Steam`

// onRun is the fake wine hook: SteamSetup.exe creates steam.exe, and
// `reg.exe query` answers the Steam ready check. Steam is ready at the
// READY_AFTER-th query (default: the first); READY_COUNT is the counter file.
const onRun = `case "$1" in
*SteamSetup.exe)
	d="$WINEPREFIX/drive_c/Program Files (x86)/Steam"
	mkdir -p "$d" && : > "$d/steam.exe"
	;;
reg.exe)
	n=1
	if [ -n "$READY_COUNT" ]; then
		n=$(( $(cat "$READY_COUNT" 2>/dev/null || echo 0) + 1 ))
		echo "$n" > "$READY_COUNT"
	fi
	if [ "$n" -ge "${READY_AFTER:-1}" ]; then
		printf '    ActiveUser    REG_DWORD    0x1a2b\r\n'
	else
		printf '    ActiveUser    REG_DWORD    0x0\r\n'
	fi
	;;
esac`

type fixture struct {
	t        *testing.T
	s        steamapp.Service
	idx      *index.Index
	log      string // fake wine log
	regDir   string // copies of imported .reg files
	fixDir   string // index fixes
	localDir string // local fixes
	out      *bytes.Buffer
	now      time.Time
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gw.Close()
	return buf.Bytes()
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{t: t, out: &bytes.Buffer{}, now: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)}
	files := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	serveRaw := func(name string, data []byte) (string, string) {
		files["/"+name] = data
		sum := sha256.Sum256(data)
		return srv.URL + "/" + name, hex.EncodeToString(sum[:])
	}
	serve := func(name string, content map[string]string) (string, string) {
		return serveRaw(name, tarGz(t, content))
	}
	idx := &index.Index{}
	url, sha := serve("dxvk.tar.gz", map[string]string{"dxvk/x64/d3d9.dll": "dxvk-d3d9", "dxvk/x64/d3d11.dll": "dxvk-d3d11"})
	idx.Components = append(idx.Components, index.ComponentManifest{
		Name: "dxvk", Version: "2.5", URL: url, SHA256: sha, Root: "dxvk", Source: "url", Default: true,
		PrefixDLLs: map[string][]string{"x86_64": {"x64/d3d9.dll", "x64/d3d11.dll"}},
		Overrides:  []string{"d3d9", "d3d11"},
	})
	url, sha = serve("kk.tar.gz", map[string]string{"kk/icd.json": "{}"})
	idx.Components = append(idx.Components, index.ComponentManifest{
		Name: "kosmickrisp", Version: "1.0", URL: url, SHA256: sha, Root: "kk", Source: "url", Default: true,
		Env: map[string]string{"VK_DRIVER_FILES": "{dir}/icd.json", "CX_LIBVULKAN": "{dir}/lib/libvulkan.1.dylib"},
	})
	url, sha = serve("dxmt.tar.gz", map[string]string{"dxmt/x64/d3d11.dll": "dxmt-d3d11", "dxmt/lib/winemetal.so": "so"})
	idx.Components = append(idx.Components, index.ComponentManifest{
		Name: "dxmt", Version: "0.6", URL: url, SHA256: sha, Root: "dxmt", Source: "url", Default: true,
		PrefixDLLs:   map[string][]string{"x86_64": {"x64/d3d11.dll"}},
		RuntimeFiles: []index.FileMap{{From: "lib/winemetal.so", To: "lib/wine/winemetal.so"}},
	})
	idx.Profiles = []index.ProfileManifest{{
		Name: "steam", Components: []string{"dxmt", "dxvk", "kosmickrisp"},
		Filters: map[string]index.ProfileFilter{"dxvk": {PrefixDLLs: []string{"d3d9.dll"}, Overrides: []string{"d3d9"}}},
	}}
	url, sha = serveRaw("SteamSetup.exe", []byte("MZ fake Steam setup"))
	idx.Steam = &index.SteamManifest{
		SetupURL: url, SetupSHA256: sha, SetupArgs: []string{"/S"}, WindowsVersion: "win11",
		Args:     []string{"-cef-disable-gpu"},
		Registry: []fixes.RegValue{{Key: steamRegKey, Name: "WindoofTest", Type: "REG_DWORD", Value: "1"}},
		Revision: 1,
	}
	f.idx = idx
	f.fixDir = t.TempDir()
	f.localDir = t.TempDir()
	f.reloadFixes()

	rtDir := t.TempDir()
	testutil.FakeRuntime(t, rtDir)
	mustWrite(t, filepath.Join(rtDir, "windoof-runtime.toml"), []byte("wow64_new = true\nbackends = [\"wined3d\", \"dxvk\", \"dxmt\", \"vulkan\"]\n"))
	spec := "path:" + rtDir

	layout := paths.Layout{Root: filepath.Join(t.TempDir(), "Application Support")}
	f.log = filepath.Join(t.TempDir(), "wine.log")
	f.regDir = filepath.Join(t.TempDir(), "reg")
	t.Setenv("FAKEWINE_LOG", f.log)
	t.Setenv("FAKEWINE_EXIT", "")
	t.Setenv("FAKEWINE_REG_DIR", f.regDir)
	t.Setenv("FAKEWINE_ON_RUN", onRun)
	t.Setenv("FAKEWINE_ON_SERVER", "")
	t.Setenv("READY_AFTER", "")
	t.Setenv("READY_COUNT", "")
	g := config.Global{DefaultRuntime: spec}
	fetcher := download.Fetcher{Client: srv.Client(), CacheDir: layout.Cache()}
	// The Steam watcher calls the clock from its own goroutine.
	var clockMu sync.Mutex
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		f.now = f.now.Add(time.Second)
		return f.now
	}
	d := launch.Deps{
		Layout: layout, Global: g, Index: idx,
		Runtimes: wdruntime.Store{
			Sources: []wdruntime.Source{wdruntime.IndexSource{Index: idx, Layout: layout, Fetcher: fetcher}, wdruntime.PathSource{}},
			Layout:  layout, Global: g, Index: idx,
		},
		Components:   component.Store{Layout: layout, Index: idx, Fetcher: fetcher},
		Prefixes:     prefix.Manager{Layout: layout, Version: "test", Now: now},
		DepInstaller: deps.Installer{Index: idx, Fetcher: fetcher},
		Apps:         apps.Registry{Path: layout.Apps()},
		Out:          f.out,
		Now:          now,
	}
	f.s = steamapp.Service{D: d, Out: f.out, Now: now, ReadyInterval: 5 * time.Millisecond}
	return f
}

// reloadFixes loads the fix files again into the index.
func (f *fixture) reloadFixes() {
	f.t.Helper()
	db, errs := fixes.Load(f.fixDir, f.localDir)
	if len(errs) > 0 {
		f.t.Fatalf("fixes: %v", errs)
	}
	f.idx.Fixes = db
}

func (f *fixture) writeFix(name, body string) {
	f.t.Helper()
	mustWrite(f.t, filepath.Join(f.fixDir, name+".toml"), []byte(body))
	f.reloadFixes()
}

func (f *fixture) setup() {
	f.t.Helper()
	if err := f.s.Setup(context.Background()); err != nil {
		f.t.Fatalf("setup: %v", err)
	}
}

func (f *fixture) calls() []testutil.WineCall {
	if _, err := os.Stat(f.log); err != nil {
		return nil
	}
	return testutil.ReadWineLog(f.t, f.log)
}

// count returns how many logged calls have the given argv (argv[0] is
// compared by base name).
func (f *fixture) count(argv ...string) int {
	n := 0
	for _, c := range f.calls() {
		if len(c.Argv) != len(argv) {
			continue
		}
		ok := filepath.Base(c.Argv[0]) == argv[0]
		for i := 1; ok && i < len(argv); i++ {
			ok = c.Argv[i] == argv[i]
		}
		if ok {
			n++
		}
	}
	return n
}

// regFiles returns the contents of all imported .reg files in order.
func (f *fixture) regFiles() []string {
	var out []string
	for n := 1; ; n++ {
		b, err := os.ReadFile(filepath.Join(f.regDir, fmt.Sprintf("%d.reg", n)))
		if err != nil {
			return out
		}
		out = append(out, decodeReg(b))
	}
}

// decodeReg turns a UTF-16LE .reg file (with BOM) into a string. Plain
// text is returned as it is.
func decodeReg(b []byte) string {
	if len(b) < 2 || b[0] != 0xff || b[1] != 0xfe {
		return string(b)
	}
	var sb strings.Builder
	for i := 2; i+1 < len(b); i += 2 {
		sb.WriteRune(rune(uint16(b[i]) | uint16(b[i+1])<<8))
	}
	return sb.String()
}

func (f *fixture) state() prefix.State {
	f.t.Helper()
	st, err := f.s.D.Prefixes.Load("steam")
	if err != nil {
		f.t.Fatal(err)
	}
	return st
}

var (
	peOnce sync.Once
	peData []byte
	peErr  error
)

// pe returns a small Windows PE, built once like the peinfo tests do.
func pe(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not in PATH")
	}
	peOnce.Do(func() {
		dir, err := os.MkdirTemp("", "steamapp-pe")
		if err != nil {
			peErr = err
			return
		}
		defer os.Remove(dir)
		out := filepath.Join(dir, "t.exe")
		defer os.Remove(out)
		cmd := exec.Command("go", "build", "-buildvcs=false", "-o", out, "./testdata/hello")
		cmd.Dir = filepath.Join("..", "peinfo")
		cmd.Env = append(cmd.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			peErr = fmt.Errorf("go build: %v\n%s", err, b)
			return
		}
		peData, peErr = os.ReadFile(out)
	})
	if peErr != nil {
		t.Fatal(peErr)
	}
	return peData
}

// addApp writes an app manifest into lib and, if exe is not empty, a game
// exe into the app folder.
func addApp(t *testing.T, lib string, appid int, name, installDir string, flags int, exe string) {
	t.Helper()
	acf := fmt.Sprintf("\"AppState\"\n{\n\t\"appid\"\t\t\"%d\"\n\t\"name\"\t\t\"%s\"\n\t\"installdir\"\t\t\"%s\"\n\t\"StateFlags\"\t\t\"%d\"\n}\n", appid, name, installDir, flags)
	mustWrite(t, filepath.Join(lib, "steamapps", fmt.Sprintf("appmanifest_%d.acf", appid)), []byte(acf))
	dir := filepath.Join(lib, "steamapps", "common", installDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if exe != "" {
		mustWrite(t, filepath.Join(dir, exe), pe(t))
	}
}

const (
	miseID   = 32360
	miseName = "The Secret of Monkey Island™ Special Edition"
	miseDir  = "Monkey Island™ SE"
	miseExe  = "MISE.exe"
)

// miseFix is a fix for Monkey Island SE by AppID, with the given revision.
func miseFix(rev int) string {
	return fmt.Sprintf(`id = "mise"
revision = %d
[match]
steam_appid = 32360
[settings]
windows_version = "winxp"
[[registry]]
key = 'HKEY_CURRENT_USER\Software\LucasArts\MISE'
name = "Fullscreen"
type = "REG_DWORD"
value = "%d"
`, rev, rev)
}

// serveRuntime serves a fake runtime archive (with executable bin/wine) and
// returns its index entry.
func serveRuntime(t *testing.T, id string) index.RuntimeManifest {
	t.Helper()
	src := t.TempDir()
	testutil.FakeRuntime(t, src)
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, name := range []string{"bin/wine", "bin/wineserver"} {
		body, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write(body)
	}
	tw.Close()
	gw.Close()
	data := buf.Bytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(data)
	return index.RuntimeManifest{
		ID: id, URL: srv.URL + "/rt.tar.gz", SHA256: hex.EncodeToString(sum[:]),
		WineBin: "bin/wine", WineserverBin: "bin/wineserver", Arch: "x86_64",
	}
}
