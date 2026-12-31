package workspace

import (
	"os"
	"path/filepath"
	"slices"
)

// DiskRoots lists locations on the executor, never on the viewer's computer.
// A home or volume is a starting point, not a project. Do not use Container:
// it is reserved for the private projects directory inside protected state.
func DiskRoots() []Folder {
	var roots []Folder
	add := func(path string, home bool) {
		if !filepath.IsAbs(path) {
			return
		}
		path = filepath.Clean(path)
		if real, err := filepath.EvalSymlinks(path); err != nil || real != path {
			return
		}
		if info, err := os.Lstat(path); err != nil || !info.IsDir() {
			return
		}
		if slices.ContainsFunc(roots, func(root Folder) bool { return root.Path == path }) {
			return
		}
		name := filepath.Base(path)
		if filepath.Dir(path) == path {
			name = path
		}
		roots = append(roots, Folder{Name: name, Path: path, BrowseOnly: true, Home: home})
	}
	if home, err := os.UserHomeDir(); err == nil {
		if real, err := filepath.EvalSymlinks(home); err == nil && filepath.Dir(real) != real {
			add(real, true)
		}
	}
	for _, path := range volumes() {
		add(path, false)
	}
	return roots
}
