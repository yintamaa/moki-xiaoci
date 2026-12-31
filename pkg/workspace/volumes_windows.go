package workspace

import "golang.org/x/sys/windows"

func volumes() []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var paths []string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		path := string(rune('A'+i)) + ":\\"
		ptr, _ := windows.UTF16PtrFromString(path)
		switch windows.GetDriveType(ptr) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE:
			paths = append(paths, path)
		}
	}
	return paths
}
