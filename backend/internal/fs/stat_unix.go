//go:build unix

package fs

import (
	"os"
	"strconv"
	"syscall"
	"time"
)

func fileStatMeta(info os.FileInfo) (uid, gid string, ctime time.Time) {
	ctime = info.ModTime()
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		uid = strconv.FormatUint(uint64(st.Uid), 10)
		gid = strconv.FormatUint(uint64(st.Gid), 10)
		ctime = time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
	}
	return uid, gid, ctime
}
