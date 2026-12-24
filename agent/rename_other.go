//go:build !(linux && (amd64 || arm64))

package main

import (
	"os"
	"syscall"
)

// renameNoReplace fails safely on hosts other than Linux amd64/arm64 where renameat2(RENAME_NOREPLACE) is not wired.
func renameNoReplace(oldPath, newPath string) error {
	return &os.LinkError{Op: "rename", Old: oldPath, New: newPath, Err: syscall.ENOSYS}
}
