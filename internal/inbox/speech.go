package inbox

import (
	"cmp"
	"slices"
	"strings"

	"github.com/cortexobscura/kallisti-tui/internal/session"
)

func scopeLabel(scope session.AudioContext) string {
	switch scope {
	case session.Whisper:
		return "WHISPER"
	case session.Shout:
		return "SHOUT"
	case session.RoomAudio:
		return "Room"
	case session.Listener:
		return "Listen"
	default:
		return "Unknown"
	}
}

// keep the outgoing destination ahead of names, even on small terminals.
// targeted speech takes priority when only one sender fits.
func (v *voice) audioLine(width int) string {
	active := v.outputPath.active()
	ids := make([]uint32, 0, len(active))
	for id := range active {
		ids = append(ids, id)
	}
	rank := func(id uint32) int {
		switch active[id].scope {
		case session.Whisper:
			return 0
		case session.Shout:
			return 1
		default:
			return 2
		}
	}
	slices.SortFunc(ids, func(a, b uint32) int { return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b)) })
	var line strings.Builder
	if width < 32 {
		line.WriteString("→room ")
	} else {
		line.WriteString("Mic → room · ")
	}
	if len(ids) == 0 {
		line.WriteString(oneLine(v.state.Rooms[v.room]))
	}
	for i, id := range ids {
		if i > 0 {
			line.WriteString(" · ")
		}
		line.WriteString(scopeLabel(active[id].scope))
		line.WriteString(" ")
		line.WriteString(oneLine(v.state.Users[id].Name))
		if line.Len() > width*4 {
			break
		}
	}
	return line.String()
}
