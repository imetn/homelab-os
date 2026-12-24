package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/deco"
)

const (
	decoTestMain  = "02:00:00:00:01:01"
	decoTestSat   = "02:00:00:00:01:02"
	decoTestSat2  = "02:00:00:00:01:03"
	decoTestPhone = "02:00:00:00:02:01"
)

func decoTestSite() *config.SiteConfig {
	site := &config.SiteConfig{
		GatewayIP: "192.0.2.1",
		LANSubnet: "192.0.2.0/24",
		APNodes: []config.APNode{
			{ID: "deco-main", Name: "Deco A", Model: "Deco X60", IP: "192.0.2.11", MAC: decoTestMain, Source: " Deco "},
			{ID: "deco-b", Name: "Deco B", Model: "Deco X60", IP: "192.0.2.12", MAC: decoTestSat, IsMesh: true},
		},
	}
	site.Normalize()
	return site
}

func decoTestMesh() deco.Mesh {
	return deco.Mesh{
		Units: []deco.Unit{
			{MAC: decoTestSat, IP: "192.0.2.12", ParentMAC: decoTestMain, Connected: true, Backhaul: []string{"wired"}, BackhaulMbps: 1000},
			{MAC: decoTestMain, IP: "192.0.2.11", Main: true, Connected: true},
			{MAC: decoTestSat2, IP: "192.0.2.13", ParentMAC: decoTestMain, Connected: true, Backhaul: []string{"band2_4", "band5"}, BackhaulMbps: 866},
		},
		Stations: [][]deco.Station{
			{{MAC: decoTestPhone, Name: "phone", Online: true, Band: "5g", DownMbps: 12.5, UpMbps: 0.25}},
			{{MAC: decoTestPhone, Name: "phone", Online: false, Band: "2.4g"}, {MAC: "02:00:00:00:02:02", Online: true, Band: "2.4g"}, {MAC: ""}},
			{{MAC: "02:00:00:00:02:03", Online: true, Band: "wired"}},
		},
	}
}

func TestDecoAPClients(t *testing.T) {
	site := decoTestSite()
	got := decoAPClients(site, decoTestMesh())
	want := map[string]apClientInfo{
		decoTestPhone:       {UplinkNode: "deco-b", Band: "5g", Hostname: "phone", Online: true, RxMbps: 12.5, TxMbps: 0.25},
		"02:00:00:00:02:02": {UplinkNode: "deco-main", Band: "2.4g", Online: true},
		"02:00:00:00:02:03": {Band: "wired", Online: true}, // its unit is not in site.json
		decoTestSat:         {UplinkNode: "deco-main", Band: "wired", SSID: "ETH 1G", Online: true, LinkSpeedMbps: 1000},
		decoTestSat2:        {UplinkNode: "deco-main", Band: "5g", SSID: "5G Mesh 回程", Online: true, LinkSpeedMbps: 866},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d clients: %+v", len(got), got)
	}
	for mac, w := range want {
		if got[mac] != w {
			t.Errorf("%s = %+v\nwant %+v", mac, got[mac], w)
		}
	}

	// The gateway may know a unit by another MAC than the mesh does. Its IP links both.
	site.APNodes[1].MAC = "02:00:00:00:01:99"
	site.Normalize()
	got = decoAPClients(site, decoTestMesh())
	if got["02:00:00:00:01:99"].LinkSpeedMbps != 1000 || got[decoTestPhone].UplinkNode != "deco-b" {
		t.Fatalf("unit matched by IP: %+v", got)
	}
}

func TestDecoBackhaulLabels(t *testing.T) {
	for _, tc := range []struct {
		links       []string
		mbps        int
		band, label string
	}{
		{nil, 0, "", ""},
		{[]string{"wired"}, 0, "wired", "ETH"},
		{[]string{"wired"}, 100, "wired", "ETH 100M"},
		{[]string{"band5", "wired"}, 2500, "wired", "ETH 2.5G"},
		{[]string{"band2_4"}, 300, "2.4g", "2.4G Mesh"},
		{[]string{"band6"}, 300, "", ""},
	} {
		if band, label := decoBackhaul(deco.Unit{Backhaul: tc.links, BackhaulMbps: tc.mbps}); band != tc.band || label != tc.label {
			t.Errorf("%v at %d = %q, %q", tc.links, tc.mbps, band, label)
		}
	}
}

func TestDecoTelemetryLeavesMissingDataOut(t *testing.T) {
	site := decoTestSite()
	a := &Agent{life: agentLifecycle{site: site}, clients: agentClientIdentity{}}
	aps := decoAPClients(site, decoTestMesh())
	byMAC := map[string]*ClientTelemetry{
		decoTestMain:  {MAC: decoTestMain, IP: "192.0.2.11", Online: true, Band: "wired", UplinkNode: "router"},
		decoTestSat:   {MAC: decoTestSat, IP: "192.0.2.12", Band: "wired", UplinkNode: "router"},
		decoTestPhone: {MAC: decoTestPhone, IP: "192.0.2.21", Band: "wired", UplinkNode: "router"},
	}
	best := map[string]string{"192.0.2.11": decoTestMain, "192.0.2.12": decoTestSat, "192.0.2.21": decoTestPhone}
	clients, _, _, _ := buildClientsAndIPv4Maps(a, byMAC, best, aps, nil)
	nodes := buildAPNodesTelemetry(site, clients, nil, nil)
	if len(nodes) != 2 {
		t.Fatalf("nodes = %+v", nodes)
	}
	mainUnit, sat := nodes[0], nodes[1]
	if mainUnit.Source != "deco" || !mainUnit.Online || mainUnit.BackhaulSpeedMbps != 0 {
		t.Fatalf("main unit = %+v", mainUnit)
	}
	if !sat.Online || sat.Backhaul != "ETH 1G" || sat.BackhaulSpeedMbps != 1000 || sat.Clients5g != 1 || sat.BackhaulSignalDbm != 0 {
		t.Fatalf("satellite = %+v", sat)
	}
	for _, c := range clients {
		if c.MAC != decoTestPhone {
			continue
		}
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{"signalDbm", "snr", "linkSpeedMbps", "ssid"} {
			if strings.Contains(string(raw), field) {
				t.Errorf("the API shows a %s the Deco never reported: %s", field, raw)
			}
		}
	}
}

func TestDecoRefreshKeepsPositionsWithoutLiveData(t *testing.T) {
	site := decoTestSite()
	installWirelessTestEnv(t, site, t.TempDir())
	old := map[string]apClientInfo{decoTestPhone: {UplinkNode: "deco-b", Band: "5g", Online: true, RxMbps: 9, TxMbps: 1}}
	a := &Agent{sub: agentSubsystems{notify: newNotifier("")}}
	a.life.ctx = context.Background()
	refreshAfter := func(age time.Duration) map[string]apClientInfo {
		a.wireless.apClients, a.wireless.apLastOk = old, time.Now().Add(-age)
		// Both fail: site.json names neither a passwordFile nor an SSH key.
		if _, ok := site.DecoAP(); ok {
			a.refreshAPClients()
			if len(a.wireless.apClients) != len(old) {
				t.Fatal("the shared probe touched the Deco table")
			}
			a.pollDeco()
		} else {
			a.refreshAPClients()
		}
		return a.wireless.apClients
	}
	// The longest pause and a poll that used up its whole budget.
	if got := refreshAfter(90 * time.Second); got[decoTestPhone] != old[decoTestPhone] {
		t.Fatalf("one missed poll changed %+v", got)
	}
	if got := refreshAfter(3 * time.Minute); got[decoTestPhone] != (apClientInfo{UplinkNode: "deco-b", Band: "5g"}) {
		t.Fatalf("after three minutes %+v", got)
	}
	if got := refreshAfter(2 * time.Hour); len(got) != 0 {
		t.Fatalf("after two hours %+v", got)
	}
	if got := lastKnownAPClients(old, true)[decoTestPhone]; !got.Online || got.RxMbps != 0 || got.TxMbps != 0 {
		t.Fatalf("short pause %+v", got)
	}
	// Xiaomi APs keep their behavior: the table empties after a minute.
	site.APNodes[0].Source = ""
	if got := refreshAfter(2 * time.Minute); len(got) != 0 {
		t.Fatalf("without a Deco %+v", got)
	}
}

func TestDecoNeverUsesSSH(t *testing.T) {
	key := filepath.Join(t.TempDir(), "id_test")
	if err := os.WriteFile(key, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := decoTestSite()
	site.APNodes[0].SSHKeyPath = key
	installWirelessTestEnv(t, site, t.TempDir())
	if got := apSSHKeyPath(); got != "" {
		t.Fatalf("SSH key for a Deco = %q", got)
	}
	if got := site.PrimaryAPSourceLabel(); got != "Deco X60 (192.0.2.11) / Deco" {
		t.Fatalf("source label = %q", got)
	}
}

func TestDecoRefusesWalkTest(t *testing.T) {
	a := &Agent{life: agentLifecycle{site: decoTestSite()}}
	a.cache.cachedClients = []ClientTelemetry{{MAC: decoTestPhone, IP: "192.0.2.21", Online: true, Band: "5g", UplinkNode: "deco-main"}}
	a.wireless.sampleAPStation = func(context.Context, string, string) (apStationSample, bool) {
		t.Error("sampled a Deco")
		return apStationSample{}, false
	}
	mux := http.NewServeMux()
	(floorplanRoutes{a}).register(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/floorplan/surveys/capture", bytes.NewBufferString(`{"x":5200,"y":7000,"clientMac":"`+decoTestPhone+`"}`))
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "unsupported_iface") || !strings.Contains(rec.Body.String(), "Deco") {
		t.Fatalf("walk test = %d %s", rec.Code, rec.Body)
	}
}

func TestDecoPollPause(t *testing.T) {
	for _, tc := range []struct {
		active     bool
		took, want time.Duration
	}{
		{true, time.Second, 10 * time.Second}, {true, 15 * time.Second, 15 * time.Second},
		{true, time.Minute, 30 * time.Second}, {false, time.Second, 30 * time.Second},
	} {
		if got := decoPollPause(tc.active, tc.took); got != tc.want {
			t.Errorf("pause after %v, page open %v = %v, want %v", tc.took, tc.active, got, tc.want)
		}
	}
}

func TestDecoPollerStopsWithAgent(t *testing.T) {
	installWirelessTestEnv(t, decoTestSite(), t.TempDir())
	a := &Agent{sub: agentSubsystems{notify: newNotifier("")}}
	a.life.ctx, a.life.cancel = context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); a.decoPoller() }()
	a.life.cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the poller outlives the agent")
	}
}
