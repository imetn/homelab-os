package main

import (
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
	if !a.rates.wanRatePending || len(a.rates.wanRates) != 0 {
		t.Fatal("stale WAN rates after status loss")
	}
}
