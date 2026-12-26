package virt

import (
	"strings"
	"testing"
)

func TestSetNetwork(t *testing.T) {
	const card = "<interface type='network'>\n      <mac address='52:54:00:00:00:01'/>\n      <source network='default' portid='x'/>\n      <model type='virtio'/><address type='pci' slot='0x01'/></interface>"
	desc := "<domain><devices><disk type='file' device='disk'><source file='/d/a'/></disk>" + card + "</devices></domain>"
	for _, network := range []string{"bridge:br0", "network:lan", "network:it's"} {
		got, err := setNetwork(desc, network)
		if err != nil || networkOf(got) != network || strings.Count(got, "<source") != 2 {
			t.Errorf("%s: %v %s", network, err, got)
		}
		if !strings.Contains(got, "52:54:00:00:00:01") || !strings.Contains(got, "slot='0x01'") || !strings.Contains(got, "/d/a") {
			t.Error("it is another card:", got)
		}
	}
	none, _ := setNetwork(desc, "")
	if networkOf(none) != "" || strings.Contains(none, "interface") {
		t.Error(none)
	}
	if again, _ := setNetwork(none, "network:lan"); networkOf(again) != "network:lan" {
		t.Error(again)
	}
}

func TestNetworkOf(t *testing.T) {
	for desc, want := range map[string]string{
		"<domain/>": "",
		"<interface type='bridge'><source bridge=\"br0\"/></interface>":                                 "bridge:br0",
		"<interface type='direct'><source dev='eth0'/></interface>":                                     KeepNetwork,
		"<interface type='bridge'><source bridge='a'/></interface><interface type='user'></interface>":  KeepNetwork,
		"<interface type='bridge'><source bridge='a'/><virtualport type='openvswitch'/></interface>":    KeepNetwork,
		"<interface type='network' trustGuestRxFilters='yes'><source network='a &amp; b'/></interface>": "network:a & b",
	} {
		if got := networkOf(desc); got != want {
			t.Errorf("%s = %q", desc, got)
		}
	}
}
