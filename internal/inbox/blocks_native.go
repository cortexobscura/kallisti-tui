//go:build !js

package inbox

import (
	"strings"

	"github.com/cortexobscura/kallisti-tui/internal/profiles"
)

func (m *model) loadBlocks() error {
	m.saveBlock = func(name string, hide bool) (map[string]bool, error) {
		return profiles.Blocks(m.server, strings.ToLower(m.me), name, hide)
	}
	list, err := m.saveBlock("", false)
	if err == nil {
		m.blocks = list
	}
	return err
}
