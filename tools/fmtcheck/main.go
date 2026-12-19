// Command fmtcheck fails if any Go source file in the repository is not
// gofmt-formatted. It uses go/format so it works identically on every OS.
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
)

func main() {
	var bad []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".go" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		formatted, err := format.Source(src)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if !bytes.Equal(src, formatted) {
			bad = append(bad, filepath.ToSlash(path))
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "fmtcheck:", err)
		os.Exit(2)
	}
	if len(bad) == 0 {
		return
	}
	fmt.Fprintln(os.Stderr, "gofmt needed for:")
	for _, path := range bad {
		fmt.Fprintln(os.Stderr, " ", path)
	}
	os.Exit(1)
}
