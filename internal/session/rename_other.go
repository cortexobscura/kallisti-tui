//go:build !linux && !darwin && !js

package session

import (
	"errors"
	"os"
)

func renameExclusive(*os.Root, string, string) error {
	return errors.ErrUnsupported
}
