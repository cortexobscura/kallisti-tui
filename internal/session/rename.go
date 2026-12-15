//go:build linux || darwin

package session

import "os"

// both names are single path components. keep using the original directory
// even if its path was replaced while the download was in flight.
func renameExclusive(root *os.Root, tmp, name string) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	return renameAtExclusive(int(dir.Fd()), tmp, name)
}
