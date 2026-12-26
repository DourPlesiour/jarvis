//go:build !windows

package fsops

import (
	"os"
	"strings"
)

// renameNoReplace refuses to replace an existing destination. (Windows uses
// MoveFileEx, which enforces this atomically.)
func renameNoReplace(src, dst string) error {
	if fi, err := os.Lstat(dst); err == nil {
		// allow case-only renames of the same file
		if si, err2 := os.Lstat(src); err2 == nil && os.SameFile(fi, si) && strings.EqualFold(src, dst) {
			return os.Rename(src, dst)
		}
		return &os.LinkError{Op: "move", Old: src, New: dst, Err: os.ErrExist}
	}
	return os.Rename(src, dst)
}
