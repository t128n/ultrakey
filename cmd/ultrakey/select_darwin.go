//go:build darwin && cgo

package main

import (
	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/backend/darwin"
)

func newAdapter() backend.Adapter { return darwin.New() }
