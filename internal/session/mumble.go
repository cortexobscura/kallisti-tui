package session

import (
	"encoding/binary"
	"errors"

	"google.golang.org/protobuf/encoding/protowire"
)

const (
	version      = 0
	authenticate = 2
	reject       = 4
	serverSync   = 5
	userState    = 9
	maxPayload   = 8<<20 - 1
)

func number(b []byte, field protowire.Number, value uint64) []byte {
	return protowire.AppendVarint(protowire.AppendTag(b, field, protowire.VarintType), value)
}

func fieldString(b []byte, field protowire.Number, value string) []byte {
	return protowire.AppendString(protowire.AppendTag(b, field, protowire.BytesType), value)
}

func frame(kind uint16, body []byte) []byte {
	header := binary.BigEndian.AppendUint16(nil, kind)
	size := len(body)
	if size > maxPayload {
		return nil
	}
	header = binary.BigEndian.AppendUint32(header, uint32(size))
	return append(header, body...)
}

func handshake(name string) []byte {
	v := number(nil, 1, 1<<16|5<<8)
	v = fieldString(v, 2, "kallisti-tui")
	v = number(v, 5, 1<<48|5<<32)
	auth := number(fieldString(nil, 1, name), 5, 1) // opus
	return append(frame(version, v), frame(authenticate, auth)...)
}

func silence(id uint32) []byte {
	state := number(nil, 1, uint64(id))
	state = number(state, 9, 1)                   // self mute
	return frame(userState, number(state, 10, 1)) // self deaf
}

var errFrame = errors.New("invalid Mumble frame")

// retain the low-numbered fields used by the voice protocol. absent
// flags in a user state delta must not reset existing values.
type wireField struct {
	present bool
	value   uint64
	data    []byte
}

func parseFields(data []byte) ([17]wireField, error) {
	var fields [17]wireField
	for len(data) > 0 {
		field, kind, n := protowire.ConsumeField(data)
		if n < 0 {
			return fields, errFrame
		}
		if field < 17 {
			_, _, offset := protowire.ConsumeTag(data)
			switch kind {
			case protowire.VarintType:
				value, _ := protowire.ConsumeVarint(data[offset:n])
				fields[field] = wireField{present: true, value: value}
			case protowire.BytesType:
				value, _ := protowire.ConsumeBytes(data[offset:n])
				fields[field] = wireField{data: value}
			}
		}
		data = data[n:]
	}
	return fields, nil
}

// binary websocket messages can contain partial or coalesced mumble frames.
type decoder struct{ pending []byte }

func (d *decoder) feed(chunk []byte, visit func(uint16, []byte) error) error {
	d.pending = append(d.pending, chunk...)
	for len(d.pending) >= 6 {
		length := binary.BigEndian.Uint32(d.pending[2:6])
		if length > maxPayload {
			return errFrame
		}
		end := 6 + int(length)
		if len(d.pending) < end {
			break
		}
		if err := visit(binary.BigEndian.Uint16(d.pending), d.pending[6:end]); err != nil {
			return err
		}
		d.pending = d.pending[end:]
	}
	if len(d.pending) == 0 {
		d.pending = nil
	}
	return nil
}
