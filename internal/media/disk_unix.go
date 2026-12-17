//go:build unix

package media

import "syscall"

// Disk is free and total space of the filesystem holding a path.
type Disk struct {
	Free  uint64 `json:"free"`
	Total uint64 `json:"total"`
}

// DiskUsage reports space for the filesystem containing path.
func DiskUsage(path string) (Disk, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Disk{}, err
	}
	bs := uint64(st.Bsize)                                                        //nolint:gosec // block size is positive
	return Disk{Free: uint64(st.Bavail) * bs, Total: uint64(st.Blocks) * bs}, nil //nolint:gosec
}
