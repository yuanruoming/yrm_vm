package main

import "testing"

func TestFindScreen(t *testing.T) {
	for _, c := range []struct{ graphics, want string }{
		{`<graphics type='vnc' socket='/a/vnc.sock'><listen type='socket' socket='/a/vnc.sock'/></graphics>`, "unix /a/vnc.sock"},
		{`<graphics type='vnc'><listen type='socket' socket='/b/vnc.sock'/></graphics>`, "unix /b/vnc.sock"},
		{`<graphics type='vnc' port='5901' listen='127.0.0.1'><listen type='address' address='127.0.0.1'/></graphics>`, "tcp 127.0.0.1:5901"},
		{`<graphics type='vnc' port='5900' listen='0.0.0.0'><listen type='address' address='0.0.0.0'/></graphics>`, "tcp 127.0.0.1:5900"},
		{`<graphics type='vnc' port='-1' autoport='yes'/>`, ""},
		{`<graphics type='spice' port='5900'/>`, ""},
	} {
		s, err := findScreen("<domain><devices>" + c.graphics + "</devices></domain>")
		got := s.network + " " + s.address
		if err != nil {
			got = ""
		}
		if got != c.want {
			t.Errorf("%s = %q, want %q", c.graphics, got, c.want)
		}
	}
}
