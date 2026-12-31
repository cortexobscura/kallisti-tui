//go:build unix

package inbox

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }

// claim locks a private folder of this user and refuses everything else: a
// symlink, a folder of another user or one that others can enter, a folder that
// a running tui has locked, and a folder that was deleted or replaced meanwhile.
func (d *lockedFolder) claim() error {
	if err := unix.Flock(int(d.lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return err
	}
	info, err := d.lock.Stat()
	if err != nil {
		return err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || info.Mode().Perm() != 0700 || int(owner.Uid) != os.Geteuid() || !d.inPlace() {
		return errors.New("not a free private folder")
	}
	return nil
}
