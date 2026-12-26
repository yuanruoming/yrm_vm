package virt

import "testing"

func TestPassThrough(t *testing.T) {
	for _, x := range []struct {
		p    permissions
		want string
	}{
		{permissions{"0755", 0, 0}, ""},
		{permissions{"0750", 1000, 1000}, "o"},
		{permissions{"0711", 0, 0}, ""},
		{permissions{"0077", 64055, 0}, "u"},
		{permissions{"0705", 0, 64055}, "g"},
		{permissions{"0700", 64055, 0}, ""},
	} {
		if got, err := x.p.class(64055, 64055); got != x.want || err != nil {
			t.Errorf("%+v = %q %v", x.p, got, err)
		}
	}
	if got, _ := (permissions{"0700", 1000, 1000}).class(0, 0); got != "" {
		t.Error("root needs no permission")
	}
}

func TestMachineUser(t *testing.T) {
	uid, gid, ok := machineUser("<baselabel type='kvm'>+64055:+993</baselabel><baselabel type='qemu'>+1:+1</baselabel>")
	if uid != 64055 || gid != 993 || !ok {
		t.Error(uid, gid, ok)
	}
	if _, _, ok := machineUser("<model>none</model>"); ok {
		t.Error("found nobody")
	}
}

func TestChmodCommand(t *testing.T) {
	got := chmodCommand(map[string][]string{"o": {"/data", "/data/it's $(x)"}, "g": {"/g"}})
	if got != `sudo chmod g+x /g && sudo chmod o+x /data '/data/it'\''s $(x)'` {
		t.Error(got)
	}
}

func TestSystemFolder(t *testing.T) {
	for dir, want := range map[string]bool{"/": false, "/data": false, "/etc": true, "/usr/x": true, "/data/etc": false, "/libraries": false, "/var/lib": false} {
		if isSystemFolder(dir) != want {
			t.Error(dir)
		}
	}
}
