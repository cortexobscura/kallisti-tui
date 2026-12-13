package session

import (
	"slices"
	"testing"
)

func TestRecordingSnapshots(t *testing.T) {
	for data, want := range map[string][]uint32{
		`{"type":"ready","recording":[0,4],"channels":[{"id":1,"name":"test"}]}`: {0, 4},
		`{"type":"recording","channels":[7]}`:                                    {7},
		`{"type":"recording","channels":[]}`:                                     {},
	} {
		e, err := decodeEvent([]byte(data))
		if err != nil || e.Recording == nil || !slices.Equal(e.Recording, want) {
			t.Fatalf("%s: %v %v", data, e.Recording, err)
		}
	}
	for _, data := range []string{`{"type":"recording"}`, `{"type":"recording","channels":null}`, `{"type":"recording","channels":[-1]}`} {
		if _, err := decodeEvent([]byte(data)); err != ErrRefresh {
			t.Fatal(data)
		}
	}
}
