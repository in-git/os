//go:build !unix

package fs

import (
	"os"
	"time"
)

func fileStatMeta(info os.FileInfo) (uid, gid string, ctime time.Time) {
	return "", "", info.ModTime()
}
