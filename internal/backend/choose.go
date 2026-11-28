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

package backend

import (
	"github.com/mkloubert/windoof-on-mac-poc/internal/config"
	"github.com/mkloubert/windoof-on-mac-poc/internal/index"
	"github.com/mkloubert/windoof-on-mac-poc/internal/ui"
)

// Components returns the components a backend needs. wined3d needs none.
func Components(b config.Backend) []string {
	switch b {
	case config.DXMT:
		return []string{"dxmt"}
	case config.DXVK:
		return []string{"dxvk", "kosmickrisp"}
	case config.D3DMetal:
		return []string{"d3dmetal"}
	case config.Vulkan:
		return []string{"kosmickrisp"}
	}
	return nil
}

// Choice is the result of Choose.
type Choice struct {
	Backend config.Backend
	Reason  string
	// FellBackFrom is the wanted backend if Backend is a fallback, else empty.
	FellBackFrom config.Backend
}

// fallback is the next backend to try when one is not usable.
var fallback = map[config.Backend]config.Backend{
	config.DXMT:   config.DXVK,
	config.DXVK:   config.WineD3D,
	config.Vulkan: config.WineD3D,
}

// Choose picks the backend for exePath. With want == Auto it detects one from
// the exe. A backend is usable if the runtime supports it and all its
// components are available. Unusable backends fall back along
// dxmt, dxvk, wined3d. D3DMetal has no fallback and fails instead.
func Choose(want config.Backend, exePath string, caps index.Capabilities, avail func(component string) bool) (Choice, error) {
	var b config.Backend
	var reason string
	if want == config.Auto || want == "" {
		b, reason = Detect(exePath)
	} else {
		b, reason = want, ui.ReasonExplicit(string(want))
	}
	if b == config.D3DMetal {
		if !caps.Supports(b) {
			return Choice{}, ui.ErrBackendUnsupported
		}
		if !usable(b, caps, avail) {
			return Choice{}, ui.ErrD3DMetalMissing
		}
		return Choice{Backend: b, Reason: reason}, nil
	}
	cur := b
	for !usable(cur, caps, avail) {
		next, ok := fallback[cur]
		if !ok {
			next = config.WineD3D
		}
		cur = next
	}
	if cur == b {
		return Choice{Backend: b, Reason: reason}, nil
	}
	return Choice{Backend: cur, Reason: ui.ReasonFallback(reason, string(b), string(cur)), FellBackFrom: b}, nil
}

func usable(b config.Backend, caps index.Capabilities, avail func(string) bool) bool {
	if !caps.Supports(b) {
		return false
	}
	for _, c := range Components(b) {
		if !avail(c) {
			return false
		}
	}
	return true
}
