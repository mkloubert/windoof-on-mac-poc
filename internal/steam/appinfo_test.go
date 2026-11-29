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

package steam_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"sort"
	"strconv"
	"testing"

	"github.com/mkloubert/windoof-on-mac-poc/internal/steam"
)

// kvWriter writes binary KeyValues. With a string table, keys are written as
// int32 indexes into the table.
type kvWriter struct {
	buf   bytes.Buffer
	table []string
	index map[string]int
	useST bool
}

func (w *kvWriter) key(k string) {
	if !w.useST {
		w.buf.WriteString(k)
		w.buf.WriteByte(0)
		return
	}
	i, ok := w.index[k]
	if !ok {
		i = len(w.table)
		w.table = append(w.table, k)
		w.index[k] = i
	}
	_ = binary.Write(&w.buf, binary.LittleEndian, int32(i))
}

func (w *kvWriter) str(k, v string) {
	w.buf.WriteByte(1)
	w.key(k)
	w.buf.WriteString(v)
	w.buf.WriteByte(0)
}

func (w *kvWriter) i32(k string, v int32) {
	w.buf.WriteByte(2)
	w.key(k)
	_ = binary.Write(&w.buf, binary.LittleEndian, v)
}

func (w *kvWriter) open(k string) {
	w.buf.WriteByte(0)
	w.key(k)
}

func (w *kvWriter) end() { w.buf.WriteByte(8) }

// appBlob writes the binary VDF of one app and returns it.
func appBlob(w *kvWriter, appid int, launches []steam.Launch) []byte {
	w.buf.Reset()
	w.open("appinfo")
	w.i32("appid", int32(appid))
	w.open("common")
	w.str("name", "Game ™ "+strconv.Itoa(appid))
	w.buf.WriteByte(7) // uint64
	w.key("bigvalue")
	w.buf.Write(make([]byte, 8))
	w.end()
	w.open("config")
	w.open("launch")
	for i, l := range launches {
		w.open(strconv.Itoa(i))
		w.str("executable", l.Executable)
		if l.Arguments != "" {
			w.str("arguments", l.Arguments)
		}
		if l.WorkingDir != "" {
			w.str("workingdir", l.WorkingDir)
		}
		if l.Type != "" {
			w.str("type", l.Type)
		}
		w.open("config")
		if l.OSList != "" {
			w.str("oslist", l.OSList)
		}
		if l.OSArch != "" {
			w.str("osarch", l.OSArch)
		}
		w.end()
		w.end()
	}
	w.end() // launch
	w.end() // config
	w.end() // appinfo
	w.end() // root
	return bytes.Clone(w.buf.Bytes())
}

func le32(b *bytes.Buffer, v uint32) { _ = binary.Write(b, binary.LittleEndian, v) }

// writeAppinfo builds an appinfo.vdf file. version is 39, 40, 41 or 42
// (42 builds one shard file). The layout follows
// https://github.com/ValveResourceFormat/SteamAppInfo (README).
func writeAppinfo(t testing.TB, version int, apps map[int][]steam.Launch) []byte {
	t.Helper()
	ids := make([]int, 0, len(apps))
	for id := range apps {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	w := &kvWriter{index: map[string]int{}, useST: version >= 41}
	var out bytes.Buffer
	le32(&out, 0x07564400|uint32(version))
	le32(&out, 1) // universe

	if version >= 42 {
		var index, data bytes.Buffer
		for _, id := range ids {
			blob := appBlob(w, id, apps[id])
			summary := []byte{1, 2, 3, 4, 5, 6, 7}
			le32(&index, uint32(id))
			le32(&index, uint32(data.Len()))
			le32(&index, uint32(20+len(blob)))
			le32(&index, uint32(len(summary)))
			index.Write(summary)
			data.Write(make([]byte, 20)) // binary SHA-1
			data.Write(blob)
		}
		var st bytes.Buffer
		for _, s := range w.table {
			st.WriteString(s)
			st.WriteByte(0)
		}
		le32(&out, 0)                    // shard index
		le32(&out, 256)                  // shard count
		le32(&out, uint32(len(ids)))     // app count
		le32(&out, uint32(index.Len()))  // index size
		le32(&out, uint32(len(w.table))) // string count
		le32(&out, uint32(st.Len()))     // string table size
		le32(&out, uint32(data.Len()))   // data size
		le32(&out, 0)                    // index crc
		le32(&out, 0)                    // header crc
		out.Write(index.Bytes())
		out.Write(st.Bytes())
		out.Write(data.Bytes())
		return out.Bytes()
	}

	offPos := out.Len()
	if version >= 41 {
		_ = binary.Write(&out, binary.LittleEndian, int64(0))
	}
	for _, id := range ids {
		blob := appBlob(w, id, apps[id])
		var e bytes.Buffer
		le32(&e, 2)               // info state
		le32(&e, 1700000000)      // last updated
		e.Write(make([]byte, 8))  // PICS token
		e.Write(make([]byte, 20)) // SHA-1
		le32(&e, 12345)           // change number
		if version >= 40 {
			e.Write(make([]byte, 20)) // binary SHA-1
		}
		e.Write(blob)
		le32(&out, uint32(id))
		le32(&out, uint32(e.Len()))
		out.Write(e.Bytes())
	}
	le32(&out, 0) // footer
	b := out.Bytes()
	if version >= 41 {
		binary.LittleEndian.PutUint64(b[offPos:], uint64(len(b)))
		var st bytes.Buffer
		le32(&st, uint32(len(w.table)))
		for _, s := range w.table {
			st.WriteString(s)
			st.WriteByte(0)
		}
		b = append(b, st.Bytes()...)
	}
	return b
}

var sampleApps = map[int][]steam.Launch{
	10: {{Executable: "other.exe"}},
	32360: {
		{Executable: "MISE.app", Type: "default", OSList: "macos"},
		{Executable: `bin\Monkey Island™.exe`, Arguments: "-windowed", WorkingDir: "bin", Type: "default", OSList: "windows", OSArch: "32"},
		{Executable: "editor.exe", Type: "option1", OSList: "windows"},
	},
	99999: {{Executable: "last.exe", OSList: "linux"}},
}

func read(t *testing.T, data []byte, appid int) ([]steam.Launch, error) {
	t.Helper()
	return steam.ReadLaunches(bytes.NewReader(data), int64(len(data)), appid)
}

func checkSample(t *testing.T, version int) {
	t.Helper()
	data := writeAppinfo(t, version, sampleApps)
	got, err := read(t, data, 32360)
	if err != nil {
		t.Fatalf("v%d: %v", version, err)
	}
	want := sampleApps[32360]
	if len(got) != len(want) {
		t.Fatalf("v%d: got %+v", version, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("v%d: launch %d = %+v, want %+v", version, i, got[i], want[i])
		}
	}
	for _, id := range []int{10, 99999} {
		l, err := read(t, data, id)
		if err != nil || len(l) != 1 || l[0].Executable != sampleApps[id][0].Executable {
			t.Fatalf("v%d app %d: %+v %v", version, id, l, err)
		}
	}
	if _, err := read(t, data, 4242); !errors.Is(err, steam.ErrAppinfoNoApp) {
		t.Fatalf("v%d missing app: err = %v", version, err)
	}
}

// TestReadLaunchesV28 checks the files with magic byte 0x28 (version 40)
// and the older 0x27 (version 39). Both write keys as plain strings.
func TestReadLaunchesV28(t *testing.T) {
	checkSample(t, 40)
	checkSample(t, 39)
}

// TestReadLaunchesV41 checks the files with a string table (version 41)
// and the shard files (version 42).
func TestReadLaunchesV41(t *testing.T) {
	checkSample(t, 41)
	checkSample(t, 42)
}

func TestReadLaunchesBadMagic(t *testing.T) {
	for _, magic := range []uint32{0x07564426, 0x0756442B, 0x12345678, 0} {
		data := writeAppinfo(t, 40, sampleApps)
		binary.LittleEndian.PutUint32(data, magic)
		if _, err := read(t, data, 32360); !errors.Is(err, steam.ErrAppinfoFormat) {
			t.Fatalf("magic %#x: err = %v", magic, err)
		}
	}
	if _, err := read(t, []byte{1, 2}, 1); !errors.Is(err, steam.ErrAppinfoFormat) {
		t.Fatalf("short file: err = %v", err)
	}
}

func TestReadLaunchesHugeSize(t *testing.T) {
	data := writeAppinfo(t, 40, sampleApps)
	// The first entry (app 10) starts at offset 8. Its size field follows.
	binary.LittleEndian.PutUint32(data[12:], 0xFFFFFFF0)
	if _, err := read(t, data, 32360); err == nil {
		t.Fatal("expected an error for a huge size field")
	}
	data = writeAppinfo(t, 41, sampleApps)
	binary.LittleEndian.PutUint64(data[8:], 1<<62)
	if _, err := read(t, data, 32360); err == nil {
		t.Fatal("expected an error for a bad string table offset")
	}
}

func TestReadLaunchesDeepNesting(t *testing.T) {
	w := &kvWriter{index: map[string]int{}}
	w.open("appinfo")
	for i := 0; i < 200; i++ {
		w.open("x")
	}
	var e bytes.Buffer
	e.Write(make([]byte, 40+20))
	e.Write(w.buf.Bytes())
	var out bytes.Buffer
	le32(&out, 0x07564428)
	le32(&out, 1)
	le32(&out, 7)
	le32(&out, uint32(e.Len()))
	out.Write(e.Bytes())
	le32(&out, 0)
	if _, err := read(t, out.Bytes(), 7); err == nil {
		t.Fatal("expected a depth error")
	}
}

func TestReadLaunchesTruncated(t *testing.T) {
	for _, v := range []int{39, 40, 41, 42} {
		data := writeAppinfo(t, v, sampleApps)
		for n := 0; n < len(data); n++ {
			_, _ = read(t, data[:n], 32360)
			_, _ = read(t, data[:n], 99999)
		}
	}
}

func FuzzReadLaunches(f *testing.F) {
	for _, v := range []int{39, 40, 41, 42} {
		f.Add(writeAppinfo(f, v, sampleApps), 32360)
	}
	f.Fuzz(func(t *testing.T, data []byte, appid int) {
		l, err := steam.ReadLaunches(bytes.NewReader(data), int64(len(data)), appid)
		if err != nil && l != nil {
			t.Fatalf("launches with an error: %+v", l)
		}
	})
}

func TestPickWindowsPrefersDefault64(t *testing.T) {
	l := []steam.Launch{
		{Executable: "mac", OSList: "macos", Type: "default"},
		{Executable: "editor", OSList: "windows", Type: "option1", OSArch: "64"},
		{Executable: "game32", OSList: "windows", Type: "default", OSArch: "32"},
		{Executable: "game64", OSList: "windows", Type: "default", OSArch: "64"},
		{Executable: "game64b", OSList: "windows", OSArch: "64"},
	}
	got, ok := steam.PickWindows(l)
	if !ok || got.Executable != "game64" {
		t.Fatalf("got %+v %v", got, ok)
	}
	got, ok = steam.PickWindows(l[:3])
	if !ok || got.Executable != "game32" {
		t.Fatalf("got %+v %v", got, ok)
	}
	got, ok = steam.PickWindows(l[:2])
	if !ok || got.Executable != "editor" {
		t.Fatalf("got %+v %v", got, ok)
	}
	got, ok = steam.PickWindows([]steam.Launch{{Executable: "any.exe"}, {Executable: "linux", OSList: "linux"}})
	if !ok || got.Executable != "any.exe" {
		t.Fatalf("got %+v %v", got, ok)
	}
	got, ok = steam.PickWindows([]steam.Launch{{Executable: "both", OSList: "macos,windows"}})
	if !ok || got.Executable != "both" {
		t.Fatalf("got %+v %v", got, ok)
	}
	if _, ok := steam.PickWindows(l[:1]); ok {
		t.Fatal("a macOS-only list must give no result")
	}
	if _, ok := steam.PickWindows(nil); ok {
		t.Fatal("an empty list must give no result")
	}
}
