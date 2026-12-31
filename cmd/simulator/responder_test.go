package main

import (
	"bytes"
	"encoding/hex"
	"net/netip"
	"testing"
)

func frame(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const (
	me, peer   = "0200000000aa", "0200000000bb"
	arpRequest = "ffffffffffff" + peer + "0806" + "0001080006040001" + peer + "0ad5ff02" + "000000000000" + "0ad50101"
	// Echo request, identifier 1, sequence 2, payload "abc" (odd length).
	ping = me + peer + "0800" + "4500001f0001400040010000" + "0ad5ff02" + "0ad50101" + "0800000000010002616263"
)

func testResponder(up bool) *responder {
	ip := netip.MustParseAddr("10.213.1.1")
	return &responder{
		mac:     [6]byte{2, 0, 0, 0, 0, 0xaa},
		exists:  func(a netip.Addr) bool { return a == ip },
		answers: func(a netip.Addr) bool { return up && a == ip },
	}
}

func TestARP(t *testing.T) {
	want := frame(t, peer+me+"0806"+"0001080006040002"+me+"0ad50101"+peer+"0ad5ff02")
	for _, up := range []bool{true, false} {
		if got := testResponder(up).reply(frame(t, arpRequest)); !bytes.Equal(got, want) {
			t.Errorf("got  %x\nwant %x", got, want)
		}
	}
	other := frame(t, arpRequest)
	other[41] = 99
	if testResponder(true).reply(other) != nil {
		t.Error("answers for an address that is not simulated")
	}
}

func TestPing(t *testing.T) {
	in := frame(t, ping)
	out := testResponder(true).reply(in)
	if len(out) != len(in) {
		t.Fatalf("%x", out)
	}
	if checksum(out[14:34]) != 0 || checksum(out[34:]) != 0 {
		t.Error("wrong checksum")
	}
	if !bytes.Equal(out[26:30], in[30:34]) || !bytes.Equal(out[30:34], in[26:30]) || out[34] != 0 || !bytes.Equal(out[38:], in[38:]) {
		t.Errorf("%x", out)
	}
	if testResponder(false).reply(in) != nil {
		t.Error("a silent device answers")
	}
}

func TestMalformedFrames(t *testing.T) {
	r := testResponder(true)
	for _, s := range []string{arpRequest, ping} {
		full := frame(t, s)
		for n := range full {
			r.reply(full[:n]) // must not panic
		}
	}
	bad := frame(t, ping)
	bad[14] = 0x4f // header longer than the packet
	if r.reply(bad) != nil {
		t.Error("malformed packet answered")
	}
}
