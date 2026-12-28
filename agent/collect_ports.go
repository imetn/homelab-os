package main

import (
	"context"
	"encoding/json"
	"fmt"
	"homelab-agent/internal/sysx"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	gw "homelab-agent/internal/gateway"
)

type wanLineISPEntry struct {
	isp       string
	carrierID string
	checkedAt time.Time
}

var (
	wanLineISPMu    sync.RWMutex
	wanLineISPCache = make(map[string]wanLineISPEntry)
	wanISPHTTP      = &http.Client{Timeout: 2500 * time.Millisecond}
)

func classifyCarrierID(isp string) string {
	low := strings.ToLower(isp)
	switch {
	case strings.Contains(low, "telecom") || strings.Contains(low, "chinanet") || strings.Contains(low, "ctnet") || strings.Contains(low, "电信"):
		return "telecom"
	case strings.Contains(low, "unicom") || strings.Contains(low, "cncgroup") || strings.Contains(low, "联通"):
		return "unicom"
	case strings.Contains(low, "mobile") || strings.Contains(low, "cmcc") || strings.Contains(low, "移动"):
		return "mobile"
	default:
		return ""
	}
}

func refreshWanLinesISP() {
	info := readDynamicNetInfo()
	for _, wl := range info.wanLines {
		ip := strings.TrimSpace(wl.IP)
		if ip == "" || !wl.Online {
			continue
		}
		wanLineISPMu.RLock()
		ent, ok := wanLineISPCache[ip]
		wanLineISPMu.RUnlock()
		if ok && ent.isp != "" && time.Since(ent.checkedAt) < 12*time.Hour {
			continue
		}
		if ok && time.Since(ent.checkedAt) < 2*time.Minute {
			continue
		}
		req, err := http.NewRequest(http.MethodGet, "http://ip-api.com/json/"+ip+"?fields=status,isp,org", nil)
		if err != nil {
			continue
		}
		resp, err := wanISPHTTP.Do(req)
		if err != nil {
			wanLineISPMu.Lock()
			wanLineISPCache[ip] = wanLineISPEntry{checkedAt: time.Now()}
			wanLineISPMu.Unlock()
			continue
		}
		var body struct {
			Status string `json:"status"`
			ISP    string `json:"isp"`
			Org    string `json:"org"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		isp := strings.TrimSpace(body.ISP)
		if isp == "" {
			isp = strings.TrimSpace(body.Org)
		}
		wanLineISPMu.Lock()
		wanLineISPCache[ip] = wanLineISPEntry{
			isp:       isp,
			carrierID: classifyCarrierID(isp),
			checkedAt: time.Now(),
		}
		wanLineISPMu.Unlock()
	}
}

type dynamicPortRole struct {
	role        string
	label       string
	zone        string
	vlanLabel   string
	connectedTo string
}

type dynamicNetInfo struct {
	portRoles map[string]dynamicPortRole
	wanLines  []WanLineTelemetry
	fetchedAt time.Time
}

var (
	dynNetMu    sync.RWMutex
	dynNetCache dynamicNetInfo
)

func baseEthName(dev string) string {
	dev = strings.TrimSpace(dev)
	if idx := strings.IndexByte(dev, '.'); idx != -1 {
		dev = dev[:idx]
	}
	return dev
}

func readDynamicNetInfo() dynamicNetInfo {
	dynNetMu.RLock()
	if !dynNetCache.fetchedAt.IsZero() && time.Since(dynNetCache.fetchedAt) < 10*time.Second {
		cp := dynNetCache
		dynNetMu.RUnlock()
		return cp
	}
	dynNetMu.RUnlock()

	roles := make(map[string]dynamicPortRole)
	var wanLines []WanLineTelemetry

	// Map bridge members via /sys/class/net/<br>/brif/*
	bridgeOf := make(map[string]string)
	if brs, err := filepath.Glob("/sys/class/net/br-*"); err == nil {
		for _, brPath := range brs {
			brName := filepath.Base(brPath)
			entries, _ := os.ReadDir(filepath.Join(brPath, "brif"))
			for _, e := range entries {
				phys := baseEthName(e.Name())
				if strings.HasPrefix(phys, "eth") {
					bridgeOf[phys] = brName
				}
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	if raw, err := sysx.Command(ctx, "ubus", "call", "network.interface", "dump").Output(); err == nil && len(raw) > 0 {
		var dump struct {
			Interface []struct {
				Interface string `json:"interface"`
				Up        bool   `json:"up"`
				Proto     string `json:"proto"`
				Device    string `json:"device"`
				L3Device  string `json:"l3_device"`
				IPv4Addr  []struct {
					Address string `json:"address"`
					Mask    int    `json:"mask"`
				} `json:"ipv4-address"`
			} `json:"interface"`
		}
		if json.Unmarshal(raw, &dump) == nil {
			for _, it := range dump.Interface {
				if it.Interface == "loopback" {
					continue
				}
				ip := ""
				cidr := ""
				if len(it.IPv4Addr) > 0 {
					ip = it.IPv4Addr[0].Address
					if it.IPv4Addr[0].Mask > 0 {
						cidr = fmt.Sprintf("%s/%d", ip, it.IPv4Addr[0].Mask)
					}
				}
				lowIface := strings.ToLower(it.Interface)
				isWan := it.Proto == "pppoe" || strings.HasPrefix(lowIface, "wan")
				if isWan {
					phys := baseEthName(it.Device)
					if !strings.HasPrefix(phys, "eth") {
						phys = baseEthName(it.L3Device)
					}
					roleName := "WAN1"
					if lowIface == "wan2" {
						roleName = "WAN2"
					} else if lowIface == "wan3" {
						roleName = "WAN3"
					} else if strings.HasPrefix(lowIface, "wan") && len(lowIface) > 3 {
						roleName = strings.ToUpper(lowIface)
					}
					wanLines = append(wanLines, WanLineTelemetry{
						Iface:    it.Interface,
						Label:    roleName,
						Device:   phys,
						L3Device: it.L3Device,
						IP:       ip,
						Online:   it.Up && ip != "",
					})
					if strings.HasPrefix(phys, "eth") {
						roles[phys] = dynamicPortRole{
							role:        roleName,
							label:       roleName + " (" + strings.ToUpper(phys) + ")",
							zone:        "external",
							vlanLabel:   it.L3Device,
							connectedTo: ip,
						}
					}
					continue
				}
				// Match LAN / IPTV bridges to their physical eth* ports
				if lowIface == "lan" || lowIface == "iptv" {
					for phys, br := range bridgeOf {
						if br == it.Device || br == it.L3Device {
							if lowIface == "iptv" {
								roles[phys] = dynamicPortRole{
									role:        "IPTV",
									label:       "IPTV (" + strings.ToUpper(phys) + ")",
									zone:        "internal",
									vlanLabel:   br,
									connectedTo: cidr,
								}
							} else {
								roles[phys] = dynamicPortRole{
									role:        "LAN",
									label:       "LAN (" + strings.ToUpper(phys) + ")",
									zone:        "internal",
									vlanLabel:   br,
									connectedTo: cidr,
								}
							}
						}
					}
				}
			}
		}
	}

	sort.Slice(wanLines, func(i, j int) bool {
		return wanLines[i].Label < wanLines[j].Label
	})

	info := dynamicNetInfo{
		portRoles: roles,
		wanLines:  wanLines,
		fetchedAt: time.Now(),
	}
	dynNetMu.Lock()
	dynNetCache = info
	dynNetMu.Unlock()
	return info
}

func buildDynamicWanLines(ports []PortTelemetry) []WanLineTelemetry {
	info := readDynamicNetInfo()
	if len(info.wanLines) == 0 {
		return nil
	}
	portByID := make(map[string]PortTelemetry, len(ports))
	for _, p := range ports {
		portByID[strings.ToLower(p.ID)] = p
	}
	out := make([]WanLineTelemetry, len(info.wanLines))
	wanLineISPMu.RLock()
	for i, wl := range info.wanLines {
		if p, ok := portByID[strings.ToLower(wl.Device)]; ok && p.RatesValid {
			if p.RxMbps != nil {
				wl.RxMbps = *p.RxMbps
			}
			if p.TxMbps != nil {
				wl.TxMbps = *p.TxMbps
			}
		}
		if ent, ok := wanLineISPCache[wl.IP]; ok && ent.isp != "" {
			wl.ISP = ent.isp
			wl.CarrierID = ent.carrierID
		}
		out[i] = wl
	}
	wanLineISPMu.RUnlock()
	return out
}

type rawPortRead struct {
	name     string
	state    string
	speed    int
	speedOK  bool
	duplex   string
	rxB      uint64
	rxOK     bool
	txB      uint64
	txOK     bool
	crc      uint64
	crcOK    bool
	sampleAt time.Time
}

type hostNICInfo struct {
	NIC    string `json:"nic"`
	Speed  int    `json:"speed"`
	Duplex string `json:"duplex"`
	Driver string `json:"driver"`
}

var (
	hostNICMu       sync.RWMutex
	hostNICCache    map[string]hostNICInfo
	hostNICChecked  time.Time
)

func readHostNICSpeeds() map[string]hostNICInfo {
	hostNICMu.RLock()
	if !hostNICChecked.IsZero() && time.Since(hostNICChecked) < 60*time.Second {
		cp := hostNICCache
		hostNICMu.RUnlock()
		return cp
	}
	hostNICMu.RUnlock()

	pveURL := strings.TrimSpace(os.Getenv("PVE_URL"))
	keyPath := apSSHKeyPath()
	if pveURL == "" || keyPath == "" {
		return nil
	}
	// Extract PVE host IP from PVE_URL (e.g. https://192.0.2.10:8006 -> 192.0.2.10)
	host := strings.TrimPrefix(strings.TrimPrefix(pveURL, "https://"), "http://")
	if idx := strings.IndexAny(host, ":/"); idx != -1 {
		host = host[:idx]
	}
	if host == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	args := []string{"-T", "-y", "-i", keyPath, "root@" + host}
	if !isDropbearSSH() {
		args = []string{"-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new", "-o", "ConnectTimeout=2", "-i", keyPath, "root@" + host}
	}
	out, err := sysx.Command(ctx, "/usr/bin/ssh", args...).Output()
	hostNICMu.Lock()
	hostNICChecked = time.Now()
	if err == nil && len(out) > 0 {
		var parsed map[string]hostNICInfo
		if json.Unmarshal(out, &parsed) == nil && len(parsed) > 0 {
			hostNICCache = parsed
		}
	}
	cp := hostNICCache
	hostNICMu.Unlock()
	return cp
}

func readSysfsPorts(wanPort string) ([]rawPortRead, map[string]bool) {
	reads := make([]rawPortRead, 0, 6)
	present := make(map[string]bool, 6)
	var hostNICs map[string]hostNICInfo
	hostNICLoaded := false
	names := make([]string, 0, 7)
	for i := 0; i < 6; i++ {
		names = append(names, fmt.Sprintf("eth%d", i))
	}
	if regexpIface(wanPort) && wanPort != "." && wanPort != ".." {
		names = append(names, wanPort)
	}
	for _, name := range names {
		if present[name] {
			continue
		}
		base := filepath.Join("/sys/class/net", name)
		if _, err := os.Stat(base); err != nil {
			continue
		}
		present[name] = true
		state := readTrim(filepath.Join(base, "operstate"))
		speed, speedErr := strconv.Atoi(readTrim(filepath.Join(base, "speed")))
		speedOK := speedErr == nil && speed > 0
		duplex := readTrim(filepath.Join(base, "duplex"))
		if duplex == "" || duplex == "unknown" {
			duplex = "--"
		} else {
			duplex = strings.ToUpper(duplex[:1]) + duplex[1:]
		}
		if !speedOK && state == "up" {
			if !hostNICLoaded {
				hostNICs = readHostNICSpeeds()
				hostNICLoaded = true
			}
			if hn, ok := hostNICs[name]; ok && hn.Speed > 0 {
				speed = hn.Speed
				speedOK = true
				if duplex == "--" && hn.Duplex != "" {
					duplex = hn.Duplex
				}
			}
		}
		rxB, rxErr := strconv.ParseUint(readTrim(filepath.Join(base, "statistics/rx_bytes")), 10, 64)
		txB, txErr := strconv.ParseUint(readTrim(filepath.Join(base, "statistics/tx_bytes")), 10, 64)
		crc, crcErr := strconv.ParseUint(readTrim(filepath.Join(base, "statistics/rx_crc_errors")), 10, 64)
		reads = append(reads, rawPortRead{
			name:     name,
			state:    state,
			speed:    speed,
			speedOK:  speedOK,
			duplex:   duplex,
			rxB:      rxB,
			rxOK:     rxErr == nil,
			txB:      txB,
			txOK:     txErr == nil,
			crc:      crc,
			crcOK:    crcErr == nil,
			sampleAt: time.Now(),
		})
	}
	return reads, present
}

// Keep netifd latency off the two-second counter sampling path.
func (a *Agent) wanStatusWorker() {
	ticker := time.NewTicker(12 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.life.ctx.Done():
			return
		case <-ticker.C:
			a.refreshWANStatus()
		}
	}
}

func (a *Agent) refreshWANStatus() {
	wan := gw.ReadWANStatus(a.life.ctx)
	if a.life.ctx.Err() != nil {
		return
	}
	a.cache.mu.Lock()
	defer a.cache.mu.Unlock()
	missing := wan.Port() == ""
	// A single incomplete reply during redial should not blank the address.
	// Stop sampling immediately, but expire the old address on a second miss.
	if !missing || a.cache.wanPortMissing {
		a.cache.cachedWAN = wan
	}
	a.cache.wanPortMissing = missing
}

func (a *Agent) samplePortsNow() {
	// Read all /sys/class/net files completely OUTSIDE domain locks so slow NIC/sysfs calls never block telemetry.
	a.cache.mu.RLock()
	wan := a.cache.cachedWAN
	if a.cache.wanPortMissing {
		wan = gw.WANStatus{}
	}
	a.cache.mu.RUnlock()
	reads, present := readSysfsPorts(wan.Port())
	applyPortReads(a, reads, present, time.Now(), wan)
}

func applyPortReads(a *Agent, reads []rawPortRead, present map[string]bool, now time.Time, wan gw.WANStatus) {
	wanPort := wan.Port()
	ports := make([]PortTelemetry, 0, len(reads))
	histSamples := make([]portSampleInput, 0, len(reads))

	netInfo := readDynamicNetInfo()
	wanDevToIface := make(map[string]string, len(netInfo.wanLines))
	for _, wl := range netInfo.wanLines {
		if wl.Device != "" {
			wanDevToIface[strings.ToLower(wl.Device)] = wl.Iface
		}
	}
	if len(wanDevToIface) == 0 {
		wanDevToIface["eth1"] = "wan"
	}

	var aggUpBps, aggDownBps float64
	aggValid := false

	a.rates.mu.Lock()
	if a.rates.wanLineRates == nil {
		a.rates.wanLineRates = make(map[string][]RateSample, len(wanDevToIface))
	}
	// Drop stale baselines for interfaces that temporarily vanished so reappearance re-baselines cleanly
	for k := range a.rates.prevPortSamples {
		if !present[k] {
			delete(a.rates.prevPortSamples, k)
		}
	}
	if wanPort != "" && a.rates.wanPort != wanPort {
		if a.rates.wanPort != "" {
			a.rates.wanRates = nil
		}
		a.rates.wanPort = wanPort
		delete(a.rates.prevPortSamples, wanPort)
	}
	if wanPort != "" && !present[wanPort] {
		a.rates.wanRatePending = true
	}
	for _, rd := range reads {
		linkUp := rd.state == "up"
		if rd.name == wanPort && wan.Device == "" && rd.state == "unknown" {
			linkUp = wan.Up
		}
		var rxMbps, txMbps float64
		var rxDelta, txDelta uint64
		var rxDeltaValid, txDeltaValid, ratesValid bool
		wanIface, isWanPort := wanDevToIface[strings.ToLower(rd.name)]
		if linkUp {
			if prev, ok := a.rates.prevPortSamples[rd.name]; ok {
				dt := rd.sampleAt.Sub(prev.ts).Seconds()
				if isWanPort || rd.name == wanPort {
					if dt > 0.2 && prev.rxValid && prev.txValid && rd.rxOK && rd.txOK && rd.rxB >= prev.rxB && rd.txB >= prev.txB {
						if isWanPort {
							a.rates.wanLineRates[wanIface] = appendRate(a.rates.wanLineRates[wanIface], rd.sampleAt, dt, rd.txB, rd.rxB, prev.txB, prev.rxB)
						}
						aggUpBps += float64(rd.txB-prev.txB) / dt
						aggDownBps += float64(rd.rxB-prev.rxB) / dt
						aggValid = true
					} else if rd.name == wanPort {
						a.rates.wanRatePending = true
					}
				}
				if dt > 0 && prev.rxValid && rd.rxOK && rd.rxB >= prev.rxB {
					rxDelta = rd.rxB - prev.rxB
					rxDeltaValid = true
				}
				if dt > 0 && prev.txValid && rd.txOK && rd.txB >= prev.txB {
					txDelta = rd.txB - prev.txB
					txDeltaValid = true
				}
				// Match live_rates.go (dt > 0.2 && dt <= 6) for instantaneous Mbps validity
				if dt > 0.2 && dt <= 6 && rxDeltaValid && txDeltaValid {
					ratesValid = true
					rxMbps = round3(float64(rxDelta) * 8.0 / 1e6 / dt)
					txMbps = round3(float64(txDelta) * 8.0 / 1e6 / dt)
				}
			} else if rd.name == wanPort {
				// First sample after startup, disconnect, or vanish establishes baseline only.
				a.rates.wanRatePending = true
			}
			if rd.rxOK || rd.txOK {
				a.rates.prevPortSamples[rd.name] = prevPortState{
					ts:      rd.sampleAt,
					rxB:     rd.rxB,
					txB:     rd.txB,
					rxValid: rd.rxOK,
					txValid: rd.txOK,
				}
			} else {
				delete(a.rates.prevPortSamples, rd.name)
			}
		} else {
			// Link down: drop baseline so no rates are reported while down and reconnection re-baselines cleanly
			delete(a.rates.prevPortSamples, rd.name)
			if rd.name == wanPort {
				a.rates.wanRatePending = true
			}
		}

		status := "down"
		if linkUp {
			if rd.speed >= 10000 {
				status = "up-10g"
			} else if rd.speed >= 2500 {
				status = "up-2.5g"
			} else {
				status = "up-1g"
			}
		}
		speed := rd.speed
		if !rd.speedOK {
			speed = 0
		}
		var speedPtr *int
		if linkUp && rd.speedOK {
			spd := speed
			speedPtr = &spd
		}
		var rxPtr, txPtr *float64
		if linkUp && ratesValid {
			rx, tx := rxMbps, txMbps
			rxPtr, txPtr = &rx, &tx
		}
		ports = append(ports, PortTelemetry{
			ID:         rd.name,
			WAN:        rd.name == wanPort,
			Status:     status,
			SpeedMbps:  speedPtr,
			Duplex:     rd.duplex,
			RxMbps:     rxPtr,
			TxMbps:     txPtr,
			CRCErrors:  rd.crc,
			RatesValid: ratesValid,
		})
		histSamples = append(histSamples, portSampleInput{
			ID:         rd.name,
			LinkUp:     linkUp,
			SpeedMbps:  speed,
			RxDelta:    rxDelta,
			TxDelta:    txDelta,
			RxValid:    rxDeltaValid,
			TxValid:    txDeltaValid,
			RxMbps:     rxMbps,
			TxMbps:     txMbps,
			RatesValid: ratesValid,
			CRCErrors:  rd.crc,
			CRCValid:   rd.crcOK,
		})
	}
	if aggValid {
		series := recentRates(a.rates.wanRates, rateCapacity-1)
		a.rates.wanRates = append(series, RateSample{
			At:   now.UnixMilli(),
			Up:   int64(aggUpBps + 0.5),
			Down: int64(aggDownBps + 0.5),
		})
		a.rates.wanRatePending = false
	}
	if wanPort == "" {
		// Resume with a fresh baseline even if the physical link stayed up.
		delete(a.rates.prevPortSamples, a.rates.wanPort)
	}
	a.rates.mu.Unlock()

	a.cache.mu.Lock()
	a.cache.cachedPorts = ports
	a.cache.mu.Unlock()

	if a.sub.portHistory != nil {
		a.sub.portHistory.Record(now, histSamples)
	}
}

func (a *Agent) readPorts() []PortTelemetry {
	a.cache.mu.RLock()
	out := append([]PortTelemetry(nil), a.cache.cachedPorts...)
	a.cache.mu.RUnlock()
	if len(out) == 0 {
		a.samplePortsNow()
		a.cache.mu.RLock()
		out = append([]PortTelemetry(nil), a.cache.cachedPorts...)
		a.cache.mu.RUnlock()
	}
	netInfo := readDynamicNetInfo()
	for i := range out {
		key := strings.ToLower(out[i].ID)
		if r, ok := netInfo.portRoles[key]; ok {
			out[i].Role = r.role
			out[i].Label = r.label
			out[i].Zone = r.zone
			out[i].VlanLabel = r.vlanLabel
			out[i].ConnectedTo = r.connectedTo
		} else if out[i].Status == "down" {
			out[i].Role = "UNUSED"
			out[i].Label = strings.ToUpper(out[i].ID)
			out[i].Zone = "internal"
			out[i].VlanLabel = "—"
		}
	}
	return out
}
