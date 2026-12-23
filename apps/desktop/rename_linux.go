//go:build linux && !android

package main

import "golang.org/x/sys/unix"

func renameExclusive(from, to string) error {
	err := unix.Renameat2(unix.AT_FDCWD, from, unix.AT_FDCWD, to, unix.RENAME_NOREPLACE)
	if err == unix.ENOSYS || err == unix.EINVAL || err == unix.ENOTSUP {
		return renameChecked(from, to)
	}
	return err
}
