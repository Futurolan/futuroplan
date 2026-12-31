package main

import "errors"

// The part of SNMP v2c (RFC 3416) that a device needs to answer. It is written
// apart from the library of the application on purpose: a mistake in one of them
// would otherwise be hidden by the other.

const (
	berInteger   = 0x02
	berOctets    = 0x04
	berNull      = 0x05
	berOID       = 0x06
	berSequence  = 0x30
	berCounter32 = 0x41
	berGauge     = 0x42
	berTicks     = 0x43
	berCounter64 = 0x46

	noSuchObject = 0x80
	endOfMibView = 0x82

	pduGet      = 0xa0
	pduNext     = 0xa1
	pduResponse = 0xa2
	pduBulk     = 0xa5
)

var errBER = errors.New("invalid message")

type oid []uint32

func (a oid) compare(b oid) int {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	return len(a) - len(b)
}

// element reads one element, and returns what follows it.
func element(b []byte) (tag byte, content, rest []byte, err error) {
	if len(b) < 2 {
		return 0, nil, nil, errBER
	}
	tag, size, b := b[0], int(b[1]), b[2:]
	if size >= 0x80 {
		n := size & 0x7f
		if n == 0 || n > 3 || len(b) < n {
			return 0, nil, nil, errBER
		}
		size = 0
		for _, c := range b[:n] {
			size = size<<8 | int(c)
		}
		b = b[n:]
	}
	if size > len(b) {
		return 0, nil, nil, errBER
	}
	return tag, b[:size], b[size:], nil
}

// expect reads an element of a given kind.
func expect(b []byte, want byte) (content, rest []byte, err error) {
	tag, content, rest, err := element(b)
	if err == nil && tag != want {
		err = errBER
	}
	return content, rest, err
}

func integer(b []byte) (int, error) {
	if len(b) == 0 || len(b) > 4 {
		return 0, errBER
	}
	v := int(int8(b[0])) // #nosec G115 -- the sign
	for _, c := range b[1:] {
		v = v<<8 | int(c)
	}
	return v, nil
}

func parseOID(b []byte) (oid, error) {
	var out oid
	v := uint32(0)
	for i, c := range b {
		if v > 1<<25-1 {
			return nil, errBER
		}
		v = v<<7 | uint32(c&0x7f)
		if c&0x80 != 0 {
			if i == len(b)-1 {
				return nil, errBER
			}
			continue
		}
		if out == nil {
			first := min(v/40, 2)
			out = append(out, first, v-40*first)
		} else {
			out = append(out, v)
		}
		v = 0
	}
	if out == nil {
		return nil, errBER
	}
	return out, nil
}

func wrap(tag byte, content ...[]byte) []byte {
	size := 0
	for _, c := range content {
		size += len(c)
	}
	out := []byte{tag}
	switch {
	case size < 0x80:
		out = append(out, byte(size))
	case size < 0x100:
		out = append(out, 0x81, byte(size))
	default:
		out = append(out, 0x82, byte(size>>8), byte(size)) // #nosec G115 -- smaller than a packet
	}
	for _, c := range content {
		out = append(out, c...)
	}
	return out
}

func berOf(o oid) []byte {
	out := []byte{}
	put := func(v uint32) {
		for shift := 28; shift > 0; shift -= 7 {
			if v>>shift != 0 {
				out = append(out, 0x80|byte(v>>shift)) // #nosec G115 -- 7 bits
			}
		}
		out = append(out, byte(v&0x7f))
	}
	put(o[0]*40 + o[1])
	for _, v := range o[2:] {
		put(v)
	}
	return wrap(berOID, out)
}

// berNumber writes a number that is never negative.
func berNumber(tag byte, v uint64) []byte {
	var out []byte
	for shift := 56; shift > 0; shift -= 8 {
		if len(out) > 0 || v>>shift != 0 {
			out = append(out, byte(v>>shift)) // #nosec G115 -- 8 bits
		}
	}
	out = append(out, byte(v)) // #nosec G115 -- 8 bits
	if out[0]&0x80 != 0 {
		out = append([]byte{0}, out...)
	}
	return wrap(tag, out)
}
