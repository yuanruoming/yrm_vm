package virt

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

// Exports are kept in one folder next to the data of the panel. Whoever wants them elsewhere
// moves them.

// File is one that may be an export.
type File struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // Unix seconds
}

const exportExt = ".tar"

// openExports opens the folder. Nothing outside of it can be reached, not even through a link.
func (h *Host) openExports() (*os.Root, error) {
	if h.exports == "" {
		return nil, errors.New("there is no folder for exports")
	}
	if err := os.MkdirAll(h.exports, 0o755); err != nil {
		return nil, plain(err)
	}
	root, err := os.OpenRoot(h.exports)
	if err != nil {
		return nil, plain(err)
	}
	return root, nil
}

// Exports lists the files that can be imported, the newest first.
func (h *Host) Exports() ([]File, error) {
	root, err := h.openExports()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, plain(err)
	}
	out := []File{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !strings.EqualFold(path.Ext(e.Name()), exportExt) || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err == nil {
			out = append(out, File{Name: e.Name(), Size: info.Size(), Modified: info.ModTime().Unix()})
		}
	}
	slices.SortStableFunc(out, func(a, b File) int { return int(b.Modified - a.Modified) })
	return out, nil
}

// plain leaves out the technical part of an error about a file.
func plain(err error) error {
	var p *fs.PathError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Invalid("this file no longer exists")
	case errors.As(err, &p):
		return Invalid(p.Err.Error())
	}
	return err
}
