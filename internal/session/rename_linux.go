package session

import "golang.org/x/sys/unix"

func renameAtExclusive(fd int, tmp, name string) error {
	return unix.Renameat2(fd, tmp, fd, name, unix.RENAME_NOREPLACE)
}
