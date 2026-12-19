//go:build linux

package main

import (
	"github.com/t128n/ultrakey/internal/backend"
	"github.com/t128n/ultrakey/internal/backend/linux"
)

func newAdapter() backend.Adapter { return linux.New() }
