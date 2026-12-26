//go:build !windows

package renamer

import (
	"os"
	"time"
)

func createdTime(fi os.FileInfo) time.Time { return fi.ModTime() }
