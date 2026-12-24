package main

import (
	"fmt"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/deco"
)

const (
	// apFresh is how long a table of clients stands on its own when polls fail. A Deco
	// answers slowly, so one missed poll can end 90 seconds after the last good one.
	apFresh   = time.Minute
	decoFresh = 2 * time.Minute
	// decoLastKnown is how long device positions outlive the last successful poll.
	decoLastKnown = time.Hour
	// decoKeepOnline covers a short pause, so that opening the Deco app doesn't make
	// every idle phone go offline and come back.
	decoKeepOnline = 5 * time.Minute
)

// decoNode finds the apNodes entry of a unit, by MAC and then by IP.
func decoNode(site *config.SiteConfig, u deco.Unit) (config.APNode, bool) {
	if ap, ok := site.APByMAC(u.MAC); ok {
		return ap, true
	}
	for _, ap := range site.APNodes {
		if u.IP != "" && ap.IP == u.IP {
			return ap, true
		}
	}
	return config.APNode{}, false
}

// decoAPClients maps the mesh onto the site's AP nodes. A device on a unit that
// site.json doesn't list keeps its band and gets no node, rather than a wrong one.
func decoAPClients(site *config.SiteConfig, mesh deco.Mesh) map[string]apClientInfo {
	res := make(map[string]apClientInfo)
	nodes := make([]config.APNode, len(mesh.Units))
	idByMAC := make(map[string]string, len(mesh.Units))
	for i, u := range mesh.Units {
		nodes[i], _ = decoNode(site, u)
		if u.MAC != "" {
			idByMAC[u.MAC] = nodes[i].ID
		}
	}
	for i := range mesh.Units {
		for _, st := range mesh.Stations[i] {
			if st.MAC == "" || (!st.Online && res[st.MAC].Online) {
				continue
			}
			res[st.MAC] = apClientInfo{
				UplinkNode: nodes[i].ID,
				Band:       st.Band,
				Hostname:   st.Name,
				Online:     st.Online,
				RxMbps:     round4(st.DownMbps),
				TxMbps:     round4(st.UpMbps),
			}
		}
	}
	for i, u := range mesh.Units {
		if u.Main {
			continue
		}
		mac := u.MAC
		if nodes[i].MAC != "" {
			mac = nodes[i].MAC // the address the gateway knows the unit by
		}
		if mac == "" {
			continue
		}
		band, ssid := decoBackhaul(u)
		res[mac] = apClientInfo{
			UplinkNode:    idByMAC[u.ParentMAC],
			Band:          band,
			SSID:          ssid,
			Online:        u.Connected,
			LinkSpeedMbps: u.BackhaulMbps,
		}
	}
	return res
}

// decoBackhaul describes how a satellite reaches its parent. The API has no field
// for it but the SSID, where a cable follows the "ETH1 2.5G" form of site.json.
func decoBackhaul(u deco.Unit) (band, ssid string) {
	for _, link := range u.Backhaul {
		switch {
		case link == "wired":
			switch {
			case u.BackhaulMbps >= 1000:
				return "wired", fmt.Sprintf("ETH %gG", float64(u.BackhaulMbps)/1000)
			case u.BackhaulMbps > 0:
				return "wired", fmt.Sprintf("ETH %dM", u.BackhaulMbps)
			}
			return "wired", "ETH"
		case strings.HasPrefix(link, "band5"):
			band, ssid = "5g", "5G Mesh 回程"
		case strings.HasPrefix(link, "band2") && band == "":
			band, ssid = "2.4g", "2.4G Mesh"
		}
	}
	return band, ssid
}

// lastKnownAPClients keeps where devices were attached and drops what has gone stale.
// Without it every Wi-Fi device would turn into a wired one while polling holds back.
func lastKnownAPClients(old map[string]apClientInfo, keepOnline bool) map[string]apClientInfo {
	out := make(map[string]apClientInfo, len(old))
	for mac, c := range old {
		c.Online = c.Online && keepOnline
		c.RxMbps, c.TxMbps = 0, 0
		out[mac] = c
	}
	return out
}

// decoPoller polls on its own schedule. A busy mesh can take many seconds to answer,
// which would hold up the other probes if it ran among them.
func (a *Agent) decoPoller() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		start := time.Now()
		a.pollDeco()
		done := time.Now()
		for wait := true; wait; {
			select {
			case <-a.life.ctx.Done():
				return
			case now := <-ticker.C:
				wait = now.Sub(done) < decoPollPause(a.uiActive(), done.Sub(start))
			}
		}
	}
}

// decoPollPause leaves the mesh alone at least as long as it needed to answer.
func decoPollPause(uiActive bool, took time.Duration) time.Duration {
	if !uiActive {
		return 30 * time.Second
	}
	return min(max(took, 10*time.Second), 30*time.Second)
}

func (a *Agent) pollDeco() {
	site := activeSite()
	ap, _ := site.DecoAP()
	mesh, state := a.wireless.deco.Poll(a.life.ctx, ap.IP, ap.PasswordFile, time.Now())
	var clients map[string]apClientInfo
	if state == deco.OK {
		clients = decoAPClients(site, mesh)
	}
	a.applyAPClients(clients, state, true)
}

// refreshAPClients reads the client table of a Xiaomi AP. A Deco has its own poller.
func (a *Agent) refreshAPClients() {
	if _, ok := activeSite().DecoAP(); ok {
		return
	}
	clients, ok := fetchXiaomiAPTrafficd(a.life.ctx)
	state := deco.Failed
	if ok {
		state = deco.OK
	}
	a.applyAPClients(clients, state, false)
}

func (a *Agent) applyAPClients(clients map[string]apClientInfo, state deco.State, isDeco bool) {
	if a.life.ctx.Err() != nil {
		return
	}
	if state != deco.Paused {
		a.wireless.apFailures.observe(a.sub.notify, "ap", "主 AP", state == deco.OK)
	}
	a.wireless.mu.Lock()
	defer a.wireless.mu.Unlock()
	if state == deco.OK {
		a.wireless.apClients = clients
		a.wireless.apLastOk = time.Now()
		return
	}
	if a.wireless.apLastOk.IsZero() {
		return
	}
	switch age := time.Since(a.wireless.apLastOk); {
	case isDeco && age <= decoFresh:
		// Still fresh, a missed poll changes nothing.
	case isDeco && age <= decoLastKnown:
		a.wireless.apClients = lastKnownAPClients(a.wireless.apClients, state == deco.Paused && age <= decoKeepOnline)
	case age > apFresh:
		a.wireless.apClients = make(map[string]apClientInfo)
	}
}
