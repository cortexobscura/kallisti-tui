//go:build !unix

package inbox

import (
	"errors"
	"syscall"
)

// systemOpener finds no opener on these systems, so nothing gets this far.
func detached() *syscall.SysProcAttr { return nil }

func (*lockedFolder) claim() error { return errors.ErrUnsupported }
