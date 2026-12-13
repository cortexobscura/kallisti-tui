package session

import (
	"encoding/json"
	"slices"
)

type Roles struct {
	Admins, Moderators []uint32
}

type Restriction struct {
	Channel  uint32
	Speakers []Peer
}

func (r Roles) MayPost(id *uint32, speakers []Peer) bool {
	return id != nil && (*id == 0 || slices.Contains(r.Admins, *id) || slices.Contains(r.Moderators, *id) ||
		slices.ContainsFunc(speakers, func(p Peer) bool { return p.ID == *id }))
}

// channels is the server's filtered list. private carries membership details
// for visible mirrors only and cannot establish access on its own.
func decodeAccess(kind string, data []byte) (Event, error) {
	e := Event{Type: kind}
	switch kind {
	case "channels":
		// a server with no text channels sends null. an omitted list is incomplete.
		var snapshot struct {
			Channels json.RawMessage
			Threads  []Thread
		}
		if json.Unmarshal(data, &snapshot) != nil || snapshot.Threads == nil ||
			json.Unmarshal(snapshot.Channels, &e.Channels) != nil {
			return Event{}, ErrRefresh
		}
		e.Threads = snapshot.Threads
		seen := make(map[int64]bool, len(e.Channels))
		for _, ch := range e.Channels {
			if ch.ID <= 0 || ch.Name == "" || seen[ch.ID] {
				return Event{}, ErrRefresh
			}
			seen[ch.ID] = true
		}
	case "roles":
		if json.Unmarshal(data, &e.Roles) != nil || e.Roles.Admins == nil || e.Roles.Moderators == nil {
			return Event{}, ErrRefresh
		}
	case "private", "read-only":
		var update struct{ Channels []Restriction }
		if json.Unmarshal(data, &update) != nil || update.Channels == nil {
			return Event{}, ErrRefresh
		}
		if kind == "read-only" {
			e.ReadOnly = update.Channels
		}
	}
	return e, nil
}
