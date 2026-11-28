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

// Package peinfo extracts architecture, imported DLLs and product name from
// Windows PE files.
package peinfo

import (
	"debug/pe"
	"strings"

	sw "github.com/saferwall/pe"

	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Arch is the CPU architecture of a PE file.
type Arch string

const (
	X8664   Arch = "x86_64"
	I386    Arch = "i386"
	ARM64   Arch = "arm64"
	Unknown Arch = "unknown"
)

// Info describes a PE file.
type Info struct {
	Arch    Arch
	Imports []string // lowercased DLL names
	Product string   // ProductName from the version resource, may be empty
}

// Read analyzes the PE file at path.
func Read(path string) (Info, error) {
	f, err := pe.Open(path)
	if err != nil {
		return Info{}, err
	}
	defer f.Close()

	info := Info{Arch: archOf(f.Machine)}
	info.Imports, info.Product, err = parseImportsAndProduct(path, hasImportDir(f))
	if err != nil {
		return Info{}, err
	}
	return info, nil
}

func archOf(m uint16) Arch {
	switch m {
	case pe.IMAGE_FILE_MACHINE_AMD64:
		return X8664
	case pe.IMAGE_FILE_MACHINE_I386:
		return I386
	case pe.IMAGE_FILE_MACHINE_ARM64:
		return ARM64
	}
	return Unknown
}

// hasImportDir reports whether the PE header declares an import directory.
func hasImportDir(f *pe.File) bool {
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		return oh.NumberOfRvaAndSizes > 1 && oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_IMPORT].VirtualAddress != 0
	case *pe.OptionalHeader32:
		return oh.NumberOfRvaAndSizes > 1 && oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_IMPORT].VirtualAddress != 0
	}
	return false
}

// ErrImports means the import table could not be parsed.
var ErrImports = ui.ErrPEImports

// parseImportsAndProduct reads the import table and ProductName with
// saferwall/pe. The standard library's debug/pe ImportedLibraries is a stub
// that always returns nothing, so it cannot be used for imports. A failure
// to parse the file or its imports (including a panic) yields ErrImports;
// a missing version resource is ignored.
func parseImportsAndProduct(path string, wantImports bool) (imports []string, product string, err error) {
	defer func() {
		if recover() != nil {
			imports, product, err = nil, "", ErrImports
		}
	}()
	f, err := sw.New(path, &sw.Options{})
	if err != nil {
		return nil, "", ErrImports
	}
	defer f.Close()
	if err := f.Parse(); err != nil {
		return nil, "", ErrImports
	}
	for _, imp := range f.Imports {
		imports = append(imports, strings.ToLower(imp.Name))
	}
	// saferwall only logs data directory errors. A declared import directory
	// that yields nothing means the table is damaged.
	if wantImports && len(imports) == 0 {
		return nil, "", ErrImports
	}
	if vr, verr := f.ParseVersionResources(); verr == nil {
		product = vr["ProductName"]
	}
	return imports, product, nil
}
