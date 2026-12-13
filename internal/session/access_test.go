package session

import "testing"

func TestAccessSnapshots(t *testing.T) {
	for _, data := range []string{
		`{"type":"channels","channels":null,"threads":[]}`,
		`{"type":"channels","channels":[],"threads":[]}`,
		`{"type":"private","channels":[{"channel":1,"members":[{"id":3}]}]}`,
		`{"type":"roles","admins":[],"moderators":[3]}`,
		`{"type":"read-only","channels":[{"channel":1,"speakers":[]}]}`,
	} {
		if e, err := decodeEvent([]byte(data)); err != nil || e.Type == "" {
			t.Fatalf("%s: %v", data, err)
		}
	}
	for _, data := range []string{
		`{"type":"channels","threads":[]}`,
		`{"type":"channels","channels":[{"id":1,"name":"x"},{"id":1,"name":"y"}],"threads":[]}`,
		`{"type":"channels","channels":[]}`,
		`{"type":"read-only","channels":null}`,
	} {
		if _, err := decodeEvent([]byte(data)); err != ErrRefresh {
			t.Fatal(data)
		}
	}
}

func TestReadOnlyExceptions(t *testing.T) {
	roles := Roles{Admins: []uint32{1}, Moderators: []uint32{2}}
	speakers := []Peer{{ID: 3}}
	for id := range uint32(5) {
		if roles.MayPost(&id, speakers) != (id < 4) {
			t.Fatal(id)
		}
	}
	if roles.MayPost(nil, speakers) {
		t.Fatal("unknown account may post")
	}
}
