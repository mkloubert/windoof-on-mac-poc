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

package install_test

import "encoding/binary"

// buildLnk returns a minimal shell link with LinkInfo and a local base path.
func buildLnk(target string) []byte {
	h := make([]byte, 0x4C)
	binary.LittleEndian.PutUint32(h[0:], 0x4C)
	copy(h[4:], []byte{0x01, 0x14, 0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46})
	binary.LittleEndian.PutUint32(h[20:], 1<<1) // HasLinkInfo
	const hdrSize = 0x1C
	base := append([]byte(target), 0, 0) // path + terminator + empty suffix
	var li []byte
	li = binary.LittleEndian.AppendUint32(li, uint32(hdrSize+len(base)))
	li = binary.LittleEndian.AppendUint32(li, hdrSize)
	li = binary.LittleEndian.AppendUint32(li, 1) // VolumeIDAndLocalBasePath
	li = binary.LittleEndian.AppendUint32(li, 0)
	li = binary.LittleEndian.AppendUint32(li, hdrSize)
	li = binary.LittleEndian.AppendUint32(li, 0)
	li = binary.LittleEndian.AppendUint32(li, uint32(hdrSize+len(target)+1))
	return append(append(h, li...), base...)
}
