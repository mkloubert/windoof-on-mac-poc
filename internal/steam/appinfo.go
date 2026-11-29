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

package steam

// This file reads the binary appcache/appinfo.vdf file of Steam.
//
// The layouts, magic numbers and node types come from
// ValveResourceFormat/SteamAppInfo (MIT):
//   https://github.com/ValveResourceFormat/SteamAppInfo (README.md and
//   SteamAppInfoParser/AppInfo.cs)
// and from the binary KeyValues reader of ValveResourceFormat/ValveKeyValue
// (MIT, ValveKeyValue/Deserialization/KeyValues1/KV1BinaryReader.cs and
// ValveKeyValue/KeyValues1/KV1BinaryNodeType.cs).
//
// File header: uint32 magic, uint32 universe. The magic is 0x075644XX, where
// XX is the version. Version 41 adds an int64 string table offset.
//
// App entry (versions 39 to 41), all little endian:
//   uint32 appid (0 ends the list), uint32 size (bytes after this field
//   up to the end of the entry), uint32 info state, uint32 last updated,
//   uint64 PICS token, 20 bytes SHA-1, uint32 change number,
//   20 bytes binary SHA-1 (version 40 and newer), binary KeyValues.
//
// String table (version 41): uint32 count, then null-terminated strings.
// Keys in the binary KeyValues are then int32 indexes into this table.
//
// Shard file (version 42, appcache/appinfo/appinfo_XX.vdf): magic, universe,
// shard index, shard count, app count, index size, string count, string
// table size, data size, index CRC, header CRC (all uint32). Then the index,
// the string table (strings without a count) and the data. An index entry is
// uint32 appid, data offset, data size, summary size, then summary bytes.
// A data entry is 20 bytes binary SHA-1 and the binary KeyValues.
//
// Versions 36 to 38 use other entry layouts. Steam has not written them
// since 2017, so they are reported as an unknown format.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

const (
	appinfoMagic      = 0x075644 // the upper three bytes of the magic
	appinfoMinVersion = 39
	appinfoMaxVersion = 42

	maxAppinfoEntry  = 64 << 20  // bytes of one app entry
	maxAppinfoTable  = 64 << 20  // bytes of the string table or shard index
	maxAppinfoString = 1_000_000 // strings in the string table
	maxAppinfoNodes  = 1_000_000 // KeyValues nodes in one app entry
)

// Binary KeyValues node types.
const (
	kvObject     = 0
	kvString     = 1
	kvInt32      = 2
	kvFloat32    = 3
	kvPointer    = 4
	kvWideString = 5
	kvColor      = 6
	kvUInt64     = 7
	kvEnd        = 8
	kvBinaryBlob = 9
	kvInt64      = 10
	kvAltEnd     = 11
)

var (
	// ErrAppinfoFormat means the file has a wrong or unknown magic.
	ErrAppinfoFormat = ui.ErrAppinfoFormat
	// ErrAppinfoNoApp means the file has no entry for the app.
	ErrAppinfoNoApp = ui.ErrAppinfoNoApp
)

// Launch is one config/launch/<n> entry of an app.
type Launch struct {
	Executable string
	Arguments  string
	WorkingDir string
	Type       string
	OSList     string
	OSArch     string
}

// ReadLaunches reads the launch entries of appid from an appinfo file of
// the given size. It reads only the entry of this app. The file is
// untrusted: every length is checked.
func ReadLaunches(r io.ReaderAt, size int64, appid int) ([]Launch, error) {
	hdr, err := readAt(r, size, 0, 8)
	if err != nil {
		return nil, ErrAppinfoFormat
	}
	magic := binary.LittleEndian.Uint32(hdr)
	version := magic & 0xFF
	if magic>>8 != appinfoMagic || version < appinfoMinVersion || version > appinfoMaxVersion {
		return nil, ErrAppinfoFormat
	}
	if appid <= 0 || appid > math.MaxUint32 {
		return nil, ErrAppinfoNoApp
	}

	var blob []byte
	var table []string
	if version >= 42 {
		blob, table, err = findShardEntry(r, size, uint32(appid))
	} else {
		blob, table, err = findEntry(r, size, version, uint32(appid))
	}
	if err != nil {
		return nil, err
	}
	p := &kvParser{b: blob, table: table, useTable: version >= 41}
	top, err := p.object(0)
	if err != nil {
		return nil, err
	}
	return launchesOf(KV{Children: top}), nil
}

func broken() error { return ui.ErrAppinfoBroken }

// readAt reads n bytes at off. It fails if they are not all inside the file.
func readAt(r io.ReaderAt, size, off, n int64) ([]byte, error) {
	if off < 0 || n < 0 || size < 0 || off > size || n > size-off {
		return nil, broken()
	}
	buf := make([]byte, n)
	got, err := r.ReadAt(buf, off)
	if int64(got) != n {
		if err == nil {
			err = io.ErrUnexpectedEOF
		}
		return nil, errors.Join(broken(), err)
	}
	return buf, nil
}

func u32(r io.ReaderAt, size, off int64) (uint32, error) {
	b, err := readAt(r, size, off, 4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(b), nil
}

// findEntry finds the KeyValues of appid in a file of version 39 to 41.
func findEntry(r io.ReaderAt, size int64, version, appid uint32) ([]byte, []string, error) {
	pos, end := int64(8), size
	var tableOff int64
	if version >= 41 {
		b, err := readAt(r, size, 8, 8)
		if err != nil {
			return nil, nil, err
		}
		off := binary.LittleEndian.Uint64(b)
		if off < 16 || off > uint64(size) {
			return nil, nil, broken()
		}
		tableOff, end, pos = int64(off), int64(off), 16
	}
	head := int64(40)
	if version >= 40 {
		head += 20
	}
	for {
		id, err := u32(r, end, pos)
		if err != nil {
			return nil, nil, err
		}
		if id == 0 {
			return nil, nil, ErrAppinfoNoApp
		}
		n, err := u32(r, end, pos+4)
		if err != nil {
			return nil, nil, err
		}
		esz := int64(n)
		if esz > maxAppinfoEntry || esz > end-pos-8 {
			return nil, nil, broken()
		}
		if id != appid {
			pos += 8 + esz // skip this app by its size field
			continue
		}
		if esz < head {
			return nil, nil, broken()
		}
		data, err := readAt(r, end, pos+8, esz)
		if err != nil {
			return nil, nil, err
		}
		var table []string
		if version >= 41 {
			table, err = readCountedTable(r, size, tableOff)
			if err != nil {
				return nil, nil, err
			}
		}
		return data[head:], table, nil
	}
}

// readCountedTable reads a uint32 count and then that many strings.
func readCountedTable(r io.ReaderAt, size, off int64) ([]string, error) {
	count, err := u32(r, size, off)
	if err != nil {
		return nil, err
	}
	rest := size - off - 4
	if int64(count) > maxAppinfoString || int64(count) > rest {
		return nil, broken()
	}
	data, err := readAt(r, size, off+4, min(rest, maxAppinfoTable))
	if err != nil {
		return nil, err
	}
	return splitStrings(data, count)
}

// splitStrings cuts count null-terminated strings from data.
func splitStrings(data []byte, count uint32) ([]string, error) {
	if int64(count) > maxAppinfoString || int64(count) > int64(len(data)) {
		return nil, broken()
	}
	out := make([]string, 0, count)
	for range count {
		i := bytes.IndexByte(data, 0)
		if i < 0 {
			return nil, broken()
		}
		out = append(out, string(data[:i]))
		data = data[i+1:]
	}
	return out, nil
}

// findShardEntry finds the KeyValues of appid in a shard file (version 42).
func findShardEntry(r io.ReaderAt, size int64, appid uint32) ([]byte, []string, error) {
	b, err := readAt(r, size, 8, 36)
	if err != nil {
		return nil, nil, err
	}
	f := func(i int) int64 { return int64(binary.LittleEndian.Uint32(b[i*4:])) }
	appCount, indexSize, stringCount, tableSize, dataSize := f(2), f(3), f(4), f(5), f(6)
	indexOff := int64(44)
	tableOff := indexOff + indexSize
	dataStart := tableOff + tableSize
	if indexSize > maxAppinfoTable || tableSize > maxAppinfoTable || dataStart+dataSize > size {
		return nil, nil, broken()
	}
	index, err := readAt(r, size, indexOff, indexSize)
	if err != nil {
		return nil, nil, err
	}
	for range appCount {
		if len(index) < 16 {
			return nil, nil, broken()
		}
		id := binary.LittleEndian.Uint32(index)
		off := int64(binary.LittleEndian.Uint32(index[4:]))
		n := int64(binary.LittleEndian.Uint32(index[8:]))
		summary := int64(binary.LittleEndian.Uint32(index[12:]))
		if summary > int64(len(index)-16) {
			return nil, nil, broken()
		}
		index = index[16+summary:]
		if id != appid {
			continue
		}
		if n < 20 || n > maxAppinfoEntry || off > dataSize || n > dataSize-off {
			return nil, nil, broken()
		}
		data, err := readAt(r, size, dataStart+off, n)
		if err != nil {
			return nil, nil, err
		}
		tb, err := readAt(r, size, tableOff, tableSize)
		if err != nil {
			return nil, nil, err
		}
		table, err := splitStrings(tb, uint32(stringCount))
		if err != nil {
			return nil, nil, err
		}
		return data[20:], table, nil
	}
	return nil, nil, ErrAppinfoNoApp
}

// kvParser reads binary KeyValues from a byte slice.
type kvParser struct {
	b        []byte
	pos      int
	table    []string
	useTable bool
	nodes    int
}

func (p *kvParser) take(n int) ([]byte, error) {
	if n < 0 || n > len(p.b)-p.pos {
		return nil, errors.New(ui.ErrVDFUnterminated)
	}
	out := p.b[p.pos : p.pos+n]
	p.pos += n
	return out, nil
}

func (p *kvParser) cstring() (string, error) {
	i := bytes.IndexByte(p.b[p.pos:], 0)
	if i < 0 {
		return "", errors.New(ui.ErrVDFUnterminated)
	}
	s := string(p.b[p.pos : p.pos+i])
	p.pos += i + 1
	return s, nil
}

func (p *kvParser) key() (string, error) {
	if !p.useTable {
		return p.cstring()
	}
	b, err := p.take(4)
	if err != nil {
		return "", err
	}
	i := int32(binary.LittleEndian.Uint32(b))
	if i < 0 || int(i) >= len(p.table) {
		return "", broken()
	}
	return p.table[i], nil
}

// object reads nodes until an end marker.
func (p *kvParser) object(depth int) ([]KV, error) {
	if depth > maxVDFDepth {
		return nil, errors.New(ui.ErrVDFDepth)
	}
	var out []KV
	for {
		t, err := p.take(1)
		if err != nil {
			return nil, err
		}
		if t[0] == kvEnd || t[0] == kvAltEnd {
			return out, nil
		}
		p.nodes++
		if p.nodes > maxAppinfoNodes {
			return nil, errors.New(ui.ErrVDFTooBig)
		}
		k, err := p.key()
		if err != nil {
			return nil, err
		}
		node := KV{Key: k}
		switch t[0] {
		case kvObject:
			node.Children, err = p.object(depth + 1)
		case kvString:
			node.Value, err = p.cstring()
		case kvInt32, kvPointer, kvColor:
			var b []byte
			if b, err = p.take(4); err == nil {
				node.Value = strconv.FormatInt(int64(int32(binary.LittleEndian.Uint32(b))), 10)
			}
		case kvFloat32:
			var b []byte
			if b, err = p.take(4); err == nil {
				node.Value = strconv.FormatFloat(float64(math.Float32frombits(binary.LittleEndian.Uint32(b))), 'g', -1, 32)
			}
		case kvUInt64:
			var b []byte
			if b, err = p.take(8); err == nil {
				node.Value = strconv.FormatUint(binary.LittleEndian.Uint64(b), 10)
			}
		case kvInt64:
			var b []byte
			if b, err = p.take(8); err == nil {
				node.Value = strconv.FormatInt(int64(binary.LittleEndian.Uint64(b)), 10)
			}
		case kvWideString:
			node.Value, err = p.wideString()
		case kvBinaryBlob:
			var b []byte
			if b, err = p.take(4); err == nil {
				n := binary.LittleEndian.Uint32(b)
				if uint64(n) > uint64(len(p.b)-p.pos) {
					err = errors.New(ui.ErrVDFUnterminated)
				} else {
					_, err = p.take(int(n)) // the value is not needed
				}
			}
		default:
			err = broken()
		}
		if err != nil {
			return nil, err
		}
		out = append(out, node)
	}
}

// wideString reads an int32 count of UTF-16 units (Steam counts the null
// terminator) and the units.
func (p *kvParser) wideString() (string, error) {
	b, err := p.take(4)
	if err != nil {
		return "", err
	}
	n := int32(binary.LittleEndian.Uint32(b))
	if n < 0 || int(n) > (len(p.b)-p.pos)/2 {
		return "", broken()
	}
	raw, _ := p.take(int(n) * 2)
	units := make([]uint16, 0, n)
	for i := 0; i+1 < len(raw); i += 2 {
		u := binary.LittleEndian.Uint16(raw[i:])
		if u == 0 {
			break
		}
		units = append(units, u)
	}
	return string(utf16.Decode(units)), nil
}

// launchesOf returns appinfo/config/launch/<n>, sorted by n.
func launchesOf(root KV) []Launch {
	type entry struct {
		n int
		l Launch
	}
	var list []entry
	launch, _ := root.Get("appinfo", "config", "launch")
	for _, c := range launch.Children {
		if len(c.Children) == 0 {
			continue
		}
		n, err := strconv.Atoi(c.Key)
		if err != nil || n < 0 {
			n = math.MaxInt
		}
		val := func(path ...string) string {
			v, _ := c.Get(path...)
			return v.Value
		}
		list = append(list, entry{n, Launch{
			Executable: val("executable"),
			Arguments:  val("arguments"),
			WorkingDir: val("workingdir"),
			Type:       val("type"),
			OSList:     val("config", "oslist"),
			OSArch:     val("config", "osarch"),
		}})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].n < list[j].n })
	out := make([]Launch, 0, len(list))
	for _, e := range list {
		out = append(out, e.l)
	}
	return out
}

// PickWindows returns the best launch entry for Windows: OSList is empty or
// has "windows", Type "default" or empty is better than other types, OSArch
// "64" is better than none, and none is better than "32". On a tie the
// lowest index wins.
func PickWindows(l []Launch) (Launch, bool) {
	r := rankWindows(l)
	if len(r) == 0 {
		return Launch{}, false
	}
	return r[0], true
}

// rankWindows returns the Windows launch entries, best first, in the order
// that PickWindows uses.
func rankWindows(l []Launch) []Launch {
	type ranked struct {
		rank int
		l    Launch
	}
	var list []ranked
	for _, e := range l {
		if strings.TrimSpace(e.Executable) == "" || !forWindows(e.OSList) {
			continue
		}
		rank := 0
		if e.Type != "" && !strings.EqualFold(e.Type, "default") {
			rank += 10
		}
		switch strings.TrimSpace(e.OSArch) {
		case "64":
		case "":
			rank++
		default:
			rank += 2
		}
		list = append(list, ranked{rank, e})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].rank < list[j].rank })
	out := make([]Launch, 0, len(list))
	for _, e := range list {
		out = append(out, e.l)
	}
	return out
}

func forWindows(oslist string) bool {
	if strings.TrimSpace(oslist) == "" {
		return true
	}
	for _, os := range strings.Split(oslist, ",") {
		if strings.EqualFold(strings.TrimSpace(os), "windows") {
			return true
		}
	}
	return false
}
