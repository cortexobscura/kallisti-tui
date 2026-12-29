//go:build !js

package inbox

import (
	"testing"

	"go.uber.org/goleak"
)

// on js the go runtime keeps a goroutine of its own, which goleak reports.
func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }
