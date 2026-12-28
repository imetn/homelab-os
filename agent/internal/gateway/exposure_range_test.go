package gateway

import "testing"

func TestKernelEntryPortRangeTarget(t *testing.T) {
	for _, tc := range []struct{ line, target, internal, family string }{
		{`meta nfproto 2 tcp dport 5000-5010 counter packets 3 bytes 180 dnat ip to 192.0.2.30:5000-5010`, "192.0.2.30", "5000-5010", "ipv4"},
		{`meta nfproto 10 tcp dport 5000-5010 counter packets 0 bytes 0 dnat ip6 to [2001:db8::5]:5000-5010`, "2001:db8::5", "5000-5010", "ipv6"},
	} {
		r, ok := KernelEntry(tc.line, "prerouting", "inet")
		if !ok || r.restricted || r.ExternalPort != "5000-5010" || r.Target != tc.target || r.InternalPort != tc.internal || r.Family != tc.family {
			t.Errorf("KernelEntry(%q) = %+v ok=%v", tc.line, r, ok)
		}
	}
	// A target that cannot be parsed stays unknown instead of counting as checked.
	for _, target := range []string{"192.0.2.30:5010-5000", "192.0.2.30:1-70000", "192.0.2.30:1-2-3", "192.0.2.30:-5", "notanip:1-2"} {
		if r, ok := KernelEntry("tcp dport 80 dnat ip to "+target, "prerouting", "inet"); !ok || !r.restricted || r.Target != "" {
			t.Errorf("target %q = %+v ok=%v, want an unknown target", target, r, ok)
		}
	}
}

// The ruleset is written the way "nft -n list ruleset" prints it on OpenWrt 25.12.
func TestPortRangeForwardMatchesKernel(t *testing.T) {
	kernel, known := KernelExposure([]byte(`table inet fw4 {
	chain dstnat {
		type nat hook prerouting priority -100; policy accept;
		iifname "pppoe-wan" jump dstnat_wan comment "!fw4: Handle wan IPv4/IPv6 dstnat traffic"
	}
	chain input {
		type filter hook input priority 0; policy drop;
		iifname "pppoe-wan" jump input_wan comment "!fw4: Handle wan IPv4/IPv6 input traffic"
	}
	chain input_wan {
		meta nfproto 2 udp dport 68 counter packets 0 bytes 0 accept comment "!fw4: Allow-DHCP-Renew"
		meta nfproto 2 meta l4proto 2 counter packets 0 bytes 0 accept comment "!fw4: Allow-IGMP"
	}
	chain forward {
		type filter hook forward priority 0; policy drop;
		iifname "pppoe-wan" jump forward_wan comment "!fw4: Handle wan IPv4/IPv6 forward traffic"
	}
	chain forward_wan {
		meta l4proto 50 counter packets 0 bytes 0 accept comment "!fw4: Allow-IPSec-ESP"
	}
	chain dstnat_wan {
		meta nfproto 2 tcp dport 5000-5010 counter packets 3 bytes 180 dnat ip to 192.0.2.30:5000-5010 comment "!fw4: range"
		meta nfproto 2 tcp dport 8443 counter packets 1 bytes 60 dnat ip to 192.0.2.20:443 comment "!fw4: single"
	}
}
`), "pppoe-wan")
	if !known {
		t.Fatalf("a port range forward left the kernel rules unknown: %+v", kernel)
	}
	for _, ports := range []string{"5000-5010", "5000:5010"} {
		static := StaticExposure([]InventorySection{
			{Kind: "redirect", Options: map[string]string{"src": "wan", "target": "DNAT", "proto": "tcp", "src_dport": ports, "dest_ip": "192.0.2.30", "dest_port": ports}},
			{Kind: "redirect", Options: map[string]string{"src": "wan", "target": "DNAT", "proto": "tcp", "src_dport": "8443", "dest_ip": "192.0.2.20", "dest_port": "443"}},
			{Kind: "rule", Options: map[string]string{"src": "wan", "target": "ACCEPT", "proto": "udp", "dest_port": "68", "family": "ipv4"}},
			{Kind: "rule", Options: map[string]string{"src": "wan", "target": "ACCEPT", "proto": "igmp", "family": "ipv4"}},
			{Kind: "rule", Options: map[string]string{"src": "wan", "dest": "*", "target": "ACCEPT", "proto": "esp"}},
			{Kind: "redirect", Options: map[string]string{"src": "wan", "target": "DNAT", "proto": "tcp", "src_dport": "9999", "dest_ip": "192.0.2.99"}},
		})
		view := MergeExposure(static, kernel, map[string]bool{"static": true, "upnp": true, "kernel": known})
		if len(view.Entries) != 6 {
			t.Fatalf("%s: entries = %+v, want every configured rule once", ports, view.Entries)
		}
		for _, r := range view.Entries {
			want := "match"
			if r.ExternalPort == "9999" {
				want = "mismatch" // configured, but missing in the kernel
			}
			if r.Consistency != want {
				t.Errorf("%s: %s %s to %s = %q, want %s", ports, r.Protocol, r.ExternalPort, r.Target, r.Consistency, want)
			}
		}
	}
}
