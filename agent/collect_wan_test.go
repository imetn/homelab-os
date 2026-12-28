package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	gw "homelab-agent/internal/gateway"
)

func TestWANPortChangeResetsBaseline(t *testing.T) {
	a := &Agent{rates: agentRateState{prevPortSamples: make(map[string]prevPortState)}}
	start := time.Now()
	sample := func(second int, port string) {
		now := start.Add(time.Duration(second) * time.Second)
		reads := []rawPortRead{}
		for i, name := range []string{"eth0", "eth1"} {
			count := uint64(1000 * (i + 1) * second)
			reads = append(reads, rawPortRead{name: name, state: "up", sampleAt: now, rxB: count, txB: count / 2, rxOK: true, txOK: true})
		}
		applyPortReads(a, reads, map[string]bool{"eth0": true, "eth1": true}, now, gw.WANStatus{Device: port})
	}
	sample(0, "eth0")
	sample(1, "eth0")
	sample(2, "eth1")
	if !a.rates.wanRatePending || len(a.rates.wanRates) != 0 {
		t.Fatal("stale WAN rates after switch")
	}
	sample(3, "eth1")
	ports := a.readPorts()
	if ports[0].WAN || !ports[1].WAN || len(a.rates.wanRates) != 1 || a.rates.wanRates[0].Down != 2000 {
		t.Fatal(ports, a.rates.wanRates)
	}
	sample(4, "")
	if !a.rates.wanRatePending || len(a.rates.wanRates) != 1 || a.rates.wanPort != "eth1" {
		t.Fatal("an incomplete netifd reply must suspend rates and retain history")
	}
	sample(5, "eth1")
	if !a.rates.wanRatePending || len(a.rates.wanRates) != 1 {
		t.Fatal("first sample after reconnect must only rebuild the baseline")
	}
	sample(6, "eth1")
	if a.rates.wanRatePending || len(a.rates.wanRates) != 2 {
		t.Fatal("reconnect did not resume the same port history")
	}
	sample(7, "")
	sample(8, "eth0")
	if !a.rates.wanRatePending || len(a.rates.wanRates) != 0 {
		t.Fatal("a confirmed port change after an outage must start new history")
	}
}

func TestWANStatusRefreshAndSampling(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	calls := filepath.Join(dir, "calls")
	status := filepath.Join(dir, "status")
	t.Setenv("WAN_CALLS", calls)
	t.Setenv("WAN_STATUS", status)
	script := `#!/bin/sh
echo called >> "$WAN_CALLS"
[ -s "$WAN_STATUS" ] || exit 1
exec /bin/cat "$WAN_STATUS"
`
	if err := os.WriteFile(filepath.Join(dir, "ubus"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	raw := `{"up":true,"device":"eth1","l3_device":"eth1","proto":"dhcp","ipv4-address":[{"address":"192.0.2.4"}]}`
	if err := os.WriteFile(status, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	a := &Agent{rates: agentRateState{prevPortSamples: make(map[string]prevPortState)}}
	a.life.ctx, a.life.cancel = context.WithCancel(t.Context())
	a.refreshWANStatus()
	for i := 0; i < 6; i++ {
		a.samplePortsNow()
	}
	if data, err := os.ReadFile(calls); err != nil || string(data) != "called\n" {
		t.Fatalf("unexpected ubus calls: %q, %v", data, err)
	}
	if err := os.Truncate(status, 0); err != nil {
		t.Fatal(err)
	}
	a.refreshWANStatus()
	a.samplePortsNow()
	if ip, proto := a.cachedWANAddress(); ip != "192.0.2.4" || proto != "dhcp" || !a.rates.wanRatePending {
		t.Fatalf("lost address or published stale rate on first miss: %q %q", ip, proto)
	}
	a.refreshWANStatus()
	if ip, _ := a.cachedWANAddress(); ip != "" {
		t.Fatal("stale WAN address survived repeated failures")
	}
	a.life.cancel()
	a.refreshWANStatus()
	if data, err := os.ReadFile(calls); err != nil || string(data) != "called\ncalled\ncalled\n" {
		t.Fatalf("ubus ran after cancellation: %q, %v", data, err)
	}
}

func TestWANVirtualLinkAndCounterReset(t *testing.T) {
	a := &Agent{rates: agentRateState{prevPortSamples: make(map[string]prevPortState)}}
	wan := gw.WANStatus{L3Device: "pppoe-wan", Proto: "pppoe", Up: true}
	start := time.Now()
	sample := func(second int, count uint64, state string) {
		now := start.Add(time.Duration(second) * time.Second)
		port := wan.Port()
		rd := rawPortRead{name: port, state: state, sampleAt: now, rxB: count, txB: count, rxOK: true, txOK: true}
		applyPortReads(a, []rawPortRead{rd}, map[string]bool{port: true}, now, wan)
	}
	sample(0, 100, "unknown")
	sample(2, 300, "unknown")
	if ports := a.readPorts(); ports[0].Status == "down" || !ports[0].RatesValid || len(a.rates.wanRates) != 1 {
		t.Fatal("online PPP interface with unknown operstate lost its rate", ports)
	}
	sample(4, 10, "unknown")
	sample(14, 20, "unknown")
	if !a.rates.wanRatePending || len(a.rates.wanRates) != 1 {
		t.Fatal("counter reset or gap cleared history")
	}
	sample(16, 30, "unknown")
	if a.rates.wanRatePending || len(a.rates.wanRates) != 2 {
		t.Fatal("rates did not resume after gap")
	}
	sample(18, 40, "down")
	if a.readPorts()[0].Status != "down" {
		t.Fatal("explicit down ignored")
	}
	wan.Up = false
	sample(20, 50, "unknown")
	if a.readPorts()[0].Status != "down" {
		t.Fatal("offline virtual link reported up")
	}
	wan.Up = true
	wan.Device = "eth1"
	sample(22, 60, "unknown")
	if a.readPorts()[0].Status != "down" {
		t.Fatal("physical port incorrectly inherited virtual state")
	}
}
