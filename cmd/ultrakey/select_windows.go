//go:build windows

package main

import (
	"github.com/t128n/ultrakey/internal/backend"
	win "github.com/t128n/ultrakey/internal/backend/windows"
)

func newAdapter() backend.Adapter { return win.New() }
