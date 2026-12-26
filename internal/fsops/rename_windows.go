//go:build windows

package fsops

import (
	"os"

	"golang.org/x/sys/windows"
)

// renameNoReplace uses MoveFileEx without MOVEFILE_REPLACE_EXISTING, so
// Windows itself refuses to overwrite an existing destination.
func renameNoReplace(src, dst string) error {
	s, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	d, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	if err := windows.MoveFileEx(s, d, 0); err != nil {
		if err == windows.ERROR_ALREADY_EXISTS || err == windows.ERROR_FILE_EXISTS {
			return &os.LinkError{Op: "move", Old: src, New: dst, Err: os.ErrExist}
		}
		return &os.LinkError{Op: "move", Old: src, New: dst, Err: err}
	}
	return nil
}
