package fsutil

import (
	"os"
	"path/filepath"
	"syscall"
)

type DiskStat struct {
	Path  string `json:"path"`
	Total uint64 `json:"total"`
	Used  uint64 `json:"used"`
	Free  uint64 `json:"free"`
}

func Disk(path string) *DiskStat {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return nil
	}
	bs := uint64(s.Bsize)
	total, free := s.Blocks*bs, s.Bavail*bs
	used := (s.Blocks - s.Bfree) * bs
	return &DiskStat{Path: path, Total: total, Used: used, Free: free}
}

func DirSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, e := d.Info(); e == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}
