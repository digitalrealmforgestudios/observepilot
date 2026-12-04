//go:build !windows

package logging

import (
	"os"
	"strconv"
	"syscall"
)

// fileID returns a stable identity for a file (device + inode) used to
// detect rotation.
func fileID(fi os.FileInfo) string {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return strconv.FormatUint(uint64(st.Dev), 10) + ":" + strconv.FormatUint(uint64(st.Ino), 10)
	}
	return ""
}
