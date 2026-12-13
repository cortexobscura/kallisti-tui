package inbox

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/cortexobscura/kallisti-tui/internal/audio"
	"github.com/cortexobscura/kallisti-tui/internal/session"
)

type voiceRow struct {
	id    uint32
	user  bool
	label string
}

func (v *voice) rows() []voiceRow {
	speakers := v.outputPath.active()
	var rows []voiceRow
	for id, name := range v.state.Rooms {
		if id == session.TextOnly || (v.state.Lobby && id == 0) {
			continue
		}
		rows = append(rows, voiceRow{id, false, oneLine(name)})
	}
	slices.SortFunc(rows, func(a, b voiceRow) int {
		if a.label == b.label {
			return cmp.Compare(a.id, b.id)
		}
		return strings.Compare(a.label, b.label)
	})
	byRoom := make(map[uint32][]uint32)
	for id, u := range v.state.Users {
		if id != v.state.Self {
			byRoom[u.Room] = append(byRoom[u.Room], id)
		}
	}
	var out []voiceRow
	for _, r := range rows {
		out = append(out, r)
		start := len(out)
		for _, id := range byRoom[r.id] {
			u := v.state.Users[id]
			prefix := "    "
			if talk, speaking := speakers[id]; speaking {
				prefix = "  ● " + scopeLabel(talk.scope) + " "
			}
			label := fmt.Sprintf("%s%s  %d%%", prefix, oneLine(u.Name), v.volume(id))
			switch {
			case u.Deaf || u.ServerDeaf:
				label += " · deaf"
			case u.Muted || u.ServerMuted || u.Suppressed:
				label += " · muted"
			}
			out = append(out, voiceRow{id, true, label})
		}
		slices.SortFunc(out[start:], func(a, b voiceRow) int { return cmp.Compare(a.id, b.id) })
	}
	return out
}

func cycleDevice(names []string, current string) string {
	i := slices.Index(names, current) + 1
	if i >= len(names) {
		return ""
	}
	return names[i]
}

func deviceName(name string) string {
	if name == "" {
		return "default"
	}
	return oneLine(name)
}

func (m *model) voiceKey(key string) tea.Cmd {
	v := &m.voice
	if key == "esc" || key == "ctrl+v" {
		if !v.confirming {
			v.panel = false
			if v.lookup != nil {
				v.lookup = nil
				v.message = ""
			}
		}
		v.confirming = false
		return nil
	}
	if v.confirming {
		if key == "n" {
			v.confirming = false
		}
		if key != "y" {
			return nil
		}
		v.confirming = false
		if _, ok := v.state.Rooms[v.target]; !ok {
			v.message = "Room no longer available"
			return nil
		}
		engine, err := audio.Open(v.input, v.output)
		if err != nil {
			v.message = "Cannot open output or Opus · check audio setup"
			return nil
		}
		return m.joinVoice(engine, v.target)
	}
	rows := v.rows()
	v.index = max(0, min(v.index, len(rows)-1))
	switch key {
	case "j", "down":
		v.index = max(0, min(v.index+1, len(rows)-1))
	case "k", "up":
		v.index = max(0, v.index-1)
	case "+", "=", "-":
		if len(rows) > 0 && rows[v.index].user {
			id := rows[v.index].id
			if v.volumes == nil {
				v.volumes = make(map[uint32]int)
			}
			step := 10
			if key == "-" {
				step = -10
			}
			v.volumes[id] = max(0, min(200, v.volume(id)+step))
			v.route()
		}
	}
	if v.pending != nil {
		if key == "m" && !v.pending.muted {
			v.cancelUnmute = true
		}
		return nil
	}
	switch key {
	case "c":
		return m.requestVoiceChat()
	case "a", "n", "[", "]":
		v.adjustCapture(key)
		return nil
	}
	if v.engine == nil {
		switch key {
		case "i", "o":
			inputs, outputs, err := audio.Devices()
			if err != nil {
				v.message = "Cannot list audio devices"
				return nil
			}
			v.message = ""
			if key == "i" {
				v.input = cycleDevice(inputs, v.input)
			} else {
				v.output = cycleDevice(outputs, v.output)
			}
		case "enter":
			if len(rows) > 0 && !rows[v.index].user {
				v.confirming = true
				v.target = rows[v.index].id
			}
		}
		return nil
	}
	switch key {
	case "l":
		return m.leaveVoice("Left voice · audio off")
	case "m":
		if v.deaf || v.self().Deaf || v.self().ServerDeaf || v.self().Suppressed || v.self().ServerMuted {
			v.message = "Cannot unmute while deaf or restricted"
			return nil
		}
		v.message = ""
		return m.requestVoice(&voiceRequest{muted: v.mic != nil})
	case "d":
		v.message = ""
		return m.requestVoice(&voiceRequest{muted: true, deaf: !v.deaf})
	}
	return nil
}

func (v *voice) threshold() int {
	if v.capture.ThresholdDB == 0 {
		return audio.DefaultThresholdDB
	}
	return v.capture.ThresholdDB
}

func (v *voice) adjustCapture(key string) {
	if v.mic != nil {
		v.message = "Mute first to change microphone settings"
		return
	}
	v.message = ""
	switch key {
	case "a":
		v.capture.Continuous = !v.capture.Continuous
	case "n":
		if !v.capture.Noise && !audio.NoiseAvailable() {
			v.message = "RNNoise unavailable · install librnnoise"
			return
		}
		v.capture.Noise = !v.capture.Noise
	case "[", "]":
		if v.capture.Continuous {
			v.message = "Press a to enable voice detection"
			return
		}
		step := 5
		if key == "[" {
			step = -5
		}
		v.capture.ThresholdDB = max(-70, min(-20, v.threshold()+step))
	}
}

func (v *voice) captureLabel() string {
	mode := fmt.Sprintf("VAD %d dB [/] threshold", v.threshold())
	if v.capture.Continuous {
		mode = "continuous"
	}
	noise := "off"
	if v.capture.Noise {
		noise = "on"
	}
	return " a " + mode + " · n RNNoise " + noise
}

func (v *voice) recorded() bool {
	if v.engine != nil {
		return slices.Contains(v.recording, v.room)
	}
	self, ok := v.state.Users[v.state.Self]
	return ok && self.Room != session.TextOnly && slices.Contains(v.recording, self.Room)
}

func (v *voice) status() string {
	prefix := ""
	if v.recorded() {
		prefix = "REC · "
	}
	return prefix + v.micStatus()
}

func (v *voice) micStatus() string {
	if v.deviceLoss != "" {
		return v.deviceLoss + " · audio off · Ctrl+V to rejoin"
	}
	self := v.self()
	if v.mic != nil {
		state := "listening"
		if v.engine.Transmitting() {
			state = "sending"
		}
		return "MIC LIVE · " + state + " · Ctrl+G mute · " + oneLine(v.state.Rooms[v.room])
	}
	if v.pending != nil {
		if !v.pending.muted && !v.cancelUnmute {
			return "Unmuting · Ctrl+G cancel"
		}
		return "Voice · waiting for server"
	}
	if v.engine == nil {
		if self.Room == session.TextOnly {
			return "Text only · voice on another session or unclaimed"
		}
		if name, ok := v.state.Rooms[self.Room]; ok {
			return "Audio off · present in " + oneLine(name)
		}
		return "Audio off"
	}
	state := "Muted"
	if v.deaf || self.ServerDeaf || self.Deaf {
		state = "Deafened"
	}
	return state + " · " + oneLine(v.state.Rooms[v.room])
}

func (m *model) voicePanel(w, h int) string {
	v := &m.voice
	rows := v.rows()
	pos := max(0, min(v.index, len(rows)-1))
	lines := []string{m.paint(fit(" "+v.status(), w), accent), fit(" i Input   "+deviceName(v.input), w), fit(" o Output  "+deviceName(v.output), w)}
	count := h - 6
	if v.engine != nil {
		stats := v.engine.Stats()
		line := fmt.Sprintf(" Jitter %d ms · queue %d ms · underruns %d · drops %d", stats.JitterMS, stats.DepthMS, stats.Underruns, stats.Drops)
		if h >= 8 {
			lines = append(lines, fit(line, w))
			count--
		} else {
			lines[2] = fit(line, w)
		}
	}
	if count > 1 {
		lines = append(lines, fit(v.captureLabel(), w))
		count--
	} else {
		lines[1] = fit(v.captureLabel(), w)
	}
	if v.engine != nil {
		if count > 1 {
			lines = append(lines, fit(v.audioLine(w), w))
			count--
		} else {
			lines[1] = fit(v.audioLine(w), w)
		}
	}
	start := max(0, min(pos-count/2, len(rows)-count))
	for i := range count {
		line := ""
		if n := start + i; n < len(rows) {
			r := rows[n]
			line = "  " + r.label
			if !r.user && slices.Contains(v.recording, r.id) {
				line = "  REC · " + r.label
			}
			if !r.user && v.engine != nil && r.id == v.room {
				line += " · joined"
			}
			if n == pos {
				line = m.paint(fit("› "+line[2:], w), highlight)
			}
		} else if i == 0 {
			line = " No voice rooms available"
		}
		lines = append(lines, fit(line, w))
	}
	message := v.message
	hint := "Enter join muted · i/o devices"
	if v.engine != nil {
		hint = "m mute/unmute · d deafen · l leave"
		if m.chat.Initial.VoiceChats && v.joined() {
			hint = "c room chat · " + hint
		}
		if message == "" && !v.state.Lobby {
			message = "Leave stops audio · presence remains"
		}
	}
	if v.confirming {
		message = "Join " + oneLine(v.state.Rooms[v.target]) + " muted?"
		if slices.Contains(v.recording, v.target) {
			message = "RECORDING · " + message
		}
		hint = "y join · n cancel"
		if v.self().Room == session.TextOnly {
			hint = "y take voice from other device · n cancel"
		}
	}
	lines = append(lines, fit(message, w), m.paint(fit(hint, w), accent), fit("j/k select · +/- volume · Esc back", w))
	return strings.Join(lines, "\n")
}
