package deco

import (
	"encoding/base64"
	"math"
	"net"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Unit is one Deco of the mesh.
type Unit struct {
	MAC, IP   string
	ParentMAC string
	Main      bool
	Connected bool
	// Backhaul lists the links to the parent as the firmware names them, such as
	// "wired" or "band5". The main unit has none.
	Backhaul     []string
	BackhaulMbps int

	rawMAC string
}

// Station is a device attached to a unit. The API reports no signal, link rate,
// connection time or traffic totals for it.
type Station struct {
	MAC, IP, Name string
	Online        bool
	Band          string // "5g", "2.4g", "iot", "wired", or "" when the firmware says something else
	DownMbps      float64
	UpMbps        float64
}

// record is one list entry. Firmware versions differ in fields and types, so each
// field is read on its own and one odd value never costs the whole list.
type record map[string]any

func (r record) text(key string) string {
	s, _ := r[key].(string)
	return strings.TrimSpace(s)
}

func (r record) number(key string) float64 {
	switch v := r[key].(type) {
	case float64:
		return max(v, 0)
	case string:
		// "inf" parses too, and JSON can't carry it later.
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && n > 0 && !math.IsInf(n, 0) {
			return n
		}
	}
	return 0
}

func (r record) unit() Unit {
	u := Unit{
		MAC:          normalizeMAC(r.text("mac")),
		IP:           r.text("device_ip"),
		ParentMAC:    normalizeMAC(r.text("previous")),
		Main:         r.text("role") == "master",
		Connected:    r.text("group_status") == "connected",
		BackhaulMbps: int(min(r.number("backhual_speed"), 1e6)), // the firmware's own spelling
		rawMAC:       r.text("mac"),
	}
	switch v := r["connection_type"].(type) {
	case string:
		u.Backhaul = []string{v}
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				u.Backhaul = append(u.Backhaul, s)
			}
		}
	}
	return u
}

func (r record) station() Station {
	online, _ := r["online"].(bool)
	return Station{
		MAC:    normalizeMAC(r.text("mac")),
		IP:     r.text("ip"),
		Name:   decodeName(r.text("name")),
		Online: online,
		Band:   stationBand(r.text("wire_type"), r.text("connection_type"), r.text("interface")),
		// Speeds come in kbit/s. TP-Link doesn't document it; a download held at 42 Mbit/s
		// read 33159 on an X60 V3 while still ramping up, which rules out bytes and kB.
		DownMbps: r.number("down_speed") / 1000,
		UpMbps:   r.number("up_speed") / 1000,
	}
}

func stationBand(wire, connection, network string) string {
	switch {
	case wire == "wired" || connection == "wired":
		return "wired"
	case network == "iot":
		return "iot"
	case strings.HasPrefix(connection, "band5"):
		return "5g"
	case strings.HasPrefix(connection, "band2"):
		return "2.4g"
	}
	return ""
}

// normalizeMAC turns the firmware's 02-00-… form into 02:00:…, or "" for anything else.
func normalizeMAC(raw string) string {
	hw, err := net.ParseMAC(raw)
	if err != nil || len(hw) != 6 {
		return ""
	}
	return strings.ToUpper(hw.String())
}

// decodeName undoes the base64 most firmware puts around names, and keeps plain ones.
func decodeName(raw string) string {
	name := raw
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && utf8.Valid(b) {
		name = string(b)
	}
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name))
}
