package main

import "golang.org/x/sys/unix"

func renameExclusive(from, to string) error {
	err := unix.RenamexNp(from, to, unix.RENAME_EXCL)
	if err == unix.ENOTSUP || err == unix.EINVAL {
		return renameChecked(from, to)
	}
	return err
}
