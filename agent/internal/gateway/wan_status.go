package gateway

import (
	"context"
	"encoding/json"
	"net/netip"
	"time"

	"homelab-agent/internal/sysx"
)

// WANStatus keeps the device carrying frames separate from the routed link.
// On PPPoE these are typically an Ethernet port and a PPP interface.
type WANStatus struct {
	Device    string `json:"device"`
	L3Device  string `json:"l3_device"`
	Proto     string `json:"proto"`
	Up        bool   `json:"up"`
	Addresses []struct {
		Address string `json:"address"`
	} `json:"ipv4-address"`
}

func (s WANStatus) Port() string {
	if s.Device != "" {
		return s.Device
	}
	return s.L3Device
}

func (s WANStatus) IPv4() string {
	if !s.Up || s.L3Device == "" {
		return ""
	}
	for _, item := range s.Addresses {
		ip, err := netip.ParseAddr(item.Address)
		if err == nil && ip.Is4() && ip.IsGlobalUnicast() {
			return ip.String()
		}
	}
	return ""
}

func ParseWANStatus(raw []byte) WANStatus {
	var status WANStatus
	if json.Unmarshal(raw, &status) != nil {
		return WANStatus{}
	}
	return status
}

func ReadWANStatus(ctx context.Context) WANStatus {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := sysx.Command(ctx, "ubus", "call", "network.interface.wan", "status").Output()
	if err != nil {
		return WANStatus{}
	}
	return ParseWANStatus(raw)
}
