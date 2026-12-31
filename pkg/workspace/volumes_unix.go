//go:build !windows

package workspace

import (
	"os"
	"path/filepath"
	"runtime"
)

func volumes() []string {
	if runtime.GOOS != "darwin" {
		return []string{"/mnt", "/media", "/run/media", "/srv", "/opt"}
	}
	var paths []string
	items, _ := os.ReadDir("/Volumes")
	for _, item := range items {
		// macOS also exposes the startup volume as a symlink to /.
		if item.IsDir() && childName(item.Name()) {
			paths = append(paths, filepath.Join("/Volumes", item.Name()))
		}
	}
	return paths
}
