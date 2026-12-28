package main

import (
	"context"
	"encoding/json"
	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// apSSHKeyPath is empty when site.json names no key, which turns AP polling off.
func apSSHKeyPath() string {
	if ap, ok := activeSite().PrimaryAP(); ok {
		return ap.SSHKeyPath
	}
	return ""
}

func apSSHStateDir() string {
	base := activeDataDir()
	if base == "" {
		base = filepath.Join(os.TempDir(), "homelab-agent")
	}
	dir := filepath.Join(base, "ssh")
	_ = os.MkdirAll(dir, 0o700)
	_ = os.Chmod(dir, 0o700)
	return dir
}

func isDropbearSSH() bool {
	target, err := os.Readlink("/usr/bin/ssh")
	if err != nil {
		return false
	}
	lower := strings.ToLower(target)
	return strings.Contains(lower, "dropbear") || strings.Contains(lower, "dbclient")
}

func isAsusPrimaryAP(site *config.SiteConfig) bool {
	ap, ok := site.PrimaryAP()
	if !ok {
		return false
	}
	label := strings.ToUpper(ap.Model + " " + ap.Name)
	return strings.Contains(label, "ASUS") || strings.Contains(label, "RT-") || strings.Contains(label, "ZENWIFI") || strings.Contains(label, "华硕")
}

func apSSHArgs(script string, connectTimeoutSec int) []string {
	if connectTimeoutSec <= 0 {
		connectTimeoutSec = 2
	}
	target := activeSite().PrimaryAPSSHTarget()
	if isDropbearSSH() {
		return []string{
			"-y",
			"-i", apSSHKeyPath(),
			target,
			script,
		}
	}
	sshDir := apSSHStateDir()
	knownHosts := filepath.Join(sshDir, "known_hosts")
	controlPath := filepath.Join(sshDir, "ctrl-%C")
	return []string{
		"-o", "ControlMaster=auto",
		"-o", "ControlPersist=300",
		"-o", "ControlPath=" + controlPath,
		"-o", "ServerAliveInterval=15",
		"-o", "ServerAliveCountMax=2",
		"-o", "BatchMode=yes",
		"-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=" + knownHosts,
		"-o", "ConnectTimeout=" + strconv.Itoa(connectTimeoutSec),
		"-o", "HostKeyAlgorithms=ssh-rsa",
		"-o", "PubkeyAcceptedAlgorithms=+ssh-rsa",
		"-o", "KexAlgorithms=curve25519-sha256@libssh.org",
		"-o", "Ciphers=chacha20-poly1305@openssh.com,aes128-ctr",
		"-i", apSSHKeyPath(),
		target,
		script,
	}
}

func primaryAPArgs(script string) []string {
	return apSSHArgs(script, 2)
}

var reTrafficdAssoc = regexp.MustCompile(`^([0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2}){5})\s+\S+\s+\S+\s+(-?\d+)\s*dBm\s+(-?\d+)\s*dBm\s+(\d+)\s+(\d+)M(?:\s+\d+){4}\s+(\d+)M`)

func classifyAPIfname(site *config.SiteConfig, ifname string) (uplink, band, ssid string) {
	if u, b, s, matched := site.ClassifyRadioIface(ifname); matched {
		return u, b, s
	}
	primaryID := "ap-main"
	if ap, ok := site.PrimaryAP(); ok && ap.ID != "" {
		primaryID = ap.ID
	}
	switch {
	case ifname == "wl0":
		return primaryID, "5g", "WLAN 5G"
	case ifname == "wl1":
		return primaryID, "2.4g", "WLAN 2.4G"
	case ifname == "wl16" || ifname == "wl17" || ifname == "wl13":
		return primaryID, "iot", "IoT WLAN"
	default:
		return primaryID, "wired", "LAN"
	}
}

func parseTrafficdPayload(site *config.SiteConfig, trafficPart string) (map[string]apClientInfo, bool) {
	res := make(map[string]apClientInfo)
	var rawMap map[string]json.RawMessage
	if json.Unmarshal([]byte(trafficPart), &rawMap) != nil {
		return res, false
	}
	type trafficdEntry struct {
		Hostname    string `json:"hostname"`
		Ifname      string `json:"ifname"`
		Assoc       int    `json:"assoc"`
		OnlineTimer int64  `json:"online_timer"`
		IPList      []struct {
			IP          string  `json:"ip"`
			AgeingTimer int64   `json:"ageing_timer"`
			RxBytes     float64 `json:"rx_bytes"`
			TxBytes     float64 `json:"tx_bytes"`
			RxRate      float64 `json:"rx_rate"`
			TxRate      float64 `json:"tx_rate"`
		} `json:"ip_list"`
	}
	for rawMAC, rawVal := range rawMap {
		var info trafficdEntry
		if json.Unmarshal(rawVal, &info) != nil {
			continue
		}
		mac := strings.ToUpper(strings.TrimSpace(rawMAC))
		var rxB, txB, rxR, txR float64
		for _, ip := range info.IPList {
			rxB += ip.RxBytes
			txB += ip.TxBytes
			rxR += ip.RxRate
			txR += ip.TxRate
		}
		uplink, band, ssid := classifyAPIfname(site, info.Ifname)
		res[mac] = apClientInfo{
			Ifname:     info.Ifname,
			UplinkNode: uplink,
			Band:       band,
			SSID:       ssid,
			Hostname:   info.Hostname,
			Online:     info.Assoc == 1,
			UptimeSec:  info.OnlineTimer,
			RxMbps:     round4(rxR * 8.0 / 1e6),
			TxMbps:     round4(txR * 8.0 / 1e6),
			TotalRxGB:  round2(rxB / (1024 * 1024 * 1024)),
			TotalTxGB:  round2(txB / (1024 * 1024 * 1024)),
		}
	}
	return res, true
}

// mergeIWAssocList merges live per-station RSSI, SNR, PHY link speed, and any idle stations missed by Xiaomi trafficd.
func mergeIWAssocList(site *config.SiteConfig, res map[string]apClientInfo, assocPart string) {
	if assocPart == "" {
		return
	}
	curIf := ""
	for _, line := range strings.Split(assocPart, "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "===IF:") && strings.HasSuffix(trim, "===") {
			curIf = strings.TrimSuffix(strings.TrimPrefix(trim, "===IF:"), "===")
			continue
		}
		m := reTrafficdAssoc.FindStringSubmatch(trim)
		if len(m) < 7 {
			continue
		}
		mac := strings.ToUpper(m[1])
		rssi, _ := strconv.Atoi(m[2])
		snr, _ := strconv.Atoi(m[4])
		rxPhy, _ := strconv.Atoi(m[5])
		txPhy, _ := strconv.Atoi(m[6])
		phy := max(rxPhy, txPhy)

		// Map configured mesh backhaul radio MACs onto the mesh AP LAN MAC.
		uplink, band, ssid := classifyAPIfname(site, curIf)
		if curIf == "wl5" {
			meshAP, matched := site.ResolveMeshBackhaulAP(mac)
			if !matched || meshAP.MAC == "" {
				continue
			}
			mac = meshAP.MAC
			if meshAP.UplinkNode != "" {
				uplink = meshAP.UplinkNode
			}
			if meshAP.UplinkBand != "" {
				band = meshAP.UplinkBand
			}
			if meshAP.UplinkSSID != "" {
				ssid = meshAP.UplinkSSID
			} else {
				ssid = "5G Mesh 回程"
			}
		}
		if existing, ok := res[mac]; ok {
			existing.SignalDbm = rssi
			existing.SNR = snr
			if phy > 0 {
				existing.LinkSpeedMbps = phy
			}
			existing.Online = true
			if existing.Band == "wired" || existing.Ifname == "" {
				existing.Ifname = curIf
				existing.UplinkNode = uplink
				existing.Band = band
				existing.SSID = ssid
			}
			res[mac] = existing
		} else {
			res[mac] = apClientInfo{
				Ifname:        curIf,
				UplinkNode:    uplink,
				Band:          band,
				SSID:          ssid,
				Online:        true,
				SignalDbm:     rssi,
				SNR:           snr,
				LinkSpeedMbps: phy,
			}
		}
	}
}

var (
	reAsusInNetwork = regexp.MustCompile(`in network\s+(\d+)\s+seconds`)
	reAsusTxBytes   = regexp.MustCompile(`tx total bytes:\s+(\d+)`)
	reAsusRxBytes   = regexp.MustCompile(`rx data bytes:\s+(\d+)`)
	reAsusRateKbps  = regexp.MustCompile(`rate of last (?:tx|rx) pkt:\s+(\d+)\s+kbps`)
	reAsusSSID      = regexp.MustCompile(`SSID:\s*"([^"]*)"`)
	reAsusChanspec  = regexp.MustCompile(`Chanspec:\s*(2\.4|5|6)GHz\s+channel\s+\d+\s+(\d+)MHz`)
	reAsusPrimaryCh = regexp.MustCompile(`Primary channel:\s*(\d+)`)
	reAsusFirstNum  = regexp.MustCompile(`(-?\d+(?:\.\d+)?)`)
)

func resolveAsusAPNodeID(site *config.SiteConfig, apMAC string) string {
	want := strings.ToUpper(strings.TrimSpace(apMAC))
	for _, ap := range site.APNodes {
		if strings.ToUpper(strings.TrimSpace(ap.MAC)) == want && ap.ID != "" {
			return ap.ID
		}
	}
	if primary, ok := site.PrimaryAP(); ok && primary.ID != "" {
		return primary.ID
	}
	return "ap-main"
}

func parseAsusAiMeshPayload(site *config.SiteConfig, raw string) (map[string]apClientInfo, bool) {
	res := make(map[string]apClientInfo)
	clientJSON := ""
	staPart := ""
	if idx := strings.Index(raw, "===ASUS_CLIENTLIST==="); idx != -1 {
		rest := raw[idx+len("===ASUS_CLIENTLIST==="):]
		if end := strings.Index(rest, "===ASUS_WL_STA==="); end != -1 {
			clientJSON = strings.TrimSpace(rest[:end])
			staPart = rest[end+len("===ASUS_WL_STA==="):]
		} else {
			clientJSON = strings.TrimSpace(rest)
		}
	}

	noiseByIf := map[string]int{"eth7": -89, "eth6": -87}
	type staExtra struct {
		ifname    string
		uptimeSec int64
		txBytes   float64
		rxBytes   float64
		rateMbps  int
	}
	extras := make(map[string]staExtra)
	curIf := ""
	curMAC := ""
	for _, line := range strings.Split(staPart, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "===IF:") && strings.HasSuffix(trim, "==="):
			curIf = strings.TrimSuffix(strings.TrimPrefix(trim, "===IF:"), "===")
			curMAC = ""
		case strings.HasPrefix(trim, "NOISE:"):
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trim, "NOISE:"))); err == nil && n < 0 {
				noiseByIf[curIf] = n
			}
		case strings.HasPrefix(trim, "STA:"):
			curMAC = strings.ToUpper(strings.TrimSpace(strings.TrimPrefix(trim, "STA:")))
			if curMAC != "" {
				ex := extras[curMAC]
				ex.ifname = curIf
				extras[curMAC] = ex
			}
		case curMAC != "":
			ex := extras[curMAC]
			if m := reAsusInNetwork.FindStringSubmatch(trim); len(m) == 2 {
				ex.uptimeSec, _ = strconv.ParseInt(m[1], 10, 64)
			} else if m := reAsusTxBytes.FindStringSubmatch(trim); len(m) == 2 {
				ex.txBytes, _ = strconv.ParseFloat(m[1], 64)
			} else if m := reAsusRxBytes.FindStringSubmatch(trim); len(m) == 2 {
				ex.rxBytes, _ = strconv.ParseFloat(m[1], 64)
			} else if m := reAsusRateKbps.FindStringSubmatch(trim); len(m) == 2 {
				if kbps, err := strconv.Atoi(m[1]); err == nil {
					mbps := kbps / 1000
					if mbps > ex.rateMbps {
						ex.rateMbps = mbps
					}
				}
			}
			extras[curMAC] = ex
		}
	}

	if clientJSON != "" {
		var tree map[string]map[string]map[string]struct {
			IP   string `json:"ip"`
			RSSI string `json:"rssi"`
		}
		if json.Unmarshal([]byte(clientJSON), &tree) == nil {
			for apMAC, bands := range tree {
				uplink := resolveAsusAPNodeID(site, apMAC)
				for bandKey, clients := range bands {
					ifname := "eth6"
					band := "2.4g"
					ssid := "OpenWrt-2.4"
					if strings.HasPrefix(strings.ToUpper(bandKey), "5G") {
						ifname = "eth7"
						band = "5g"
						ssid = "OpenWrt"
					}
					if _, b, s, matched := site.ClassifyRadioIface(ifname); matched {
						if b != "" {
							band = b
						}
						if s != "" {
							ssid = s
						}
					}
					noise := noiseByIf[ifname]
					for rawMAC, entry := range clients {
						mac := strings.ToUpper(strings.TrimSpace(rawMAC))
						if mac == "" {
							continue
						}
						rssi, _ := strconv.Atoi(strings.TrimSpace(entry.RSSI))
						snr := 0
						if rssi < 0 && noise < 0 && rssi > noise {
							snr = rssi - noise
						}
						info := apClientInfo{
							Ifname:     ifname,
							UplinkNode: uplink,
							Band:       band,
							SSID:       ssid,
							Online:     true,
							SignalDbm:  rssi,
							SNR:        snr,
						}
						if ex, ok := extras[mac]; ok {
							info.UptimeSec = ex.uptimeSec
							info.LinkSpeedMbps = ex.rateMbps
							// Broadcom wl sta_info is from the AP's perspective:
							// AP txBytes -> client download (TotalRxGB), AP rxBytes -> client upload (TotalTxGB).
							info.TotalRxGB = round2(ex.txBytes / (1024 * 1024 * 1024))
							info.TotalTxGB = round2(ex.rxBytes / (1024 * 1024 * 1024))
						}
						res[mac] = info
					}
				}
			}
		}
	}
	return res, len(res) > 0
}

func fetchAsusAPClients(parent context.Context, site *config.SiteConfig) (map[string]apClientInfo, bool) {
	ctx, cancel := context.WithTimeout(parent, 6*time.Second)
	defer cancel()
	script := `echo "===ASUS_CLIENTLIST==="; cat /tmp/clientlist.json 2>/dev/null; echo ""; echo "===ASUS_WL_STA==="; for ifc in eth7 eth6; do echo "===IF:$ifc==="; echo "NOISE:$(wl -i $ifc noise 2>/dev/null)"; for mac in $(wl -i $ifc assoclist 2>/dev/null | awk '{print $2}'); do echo "STA:$mac"; wl -i $ifc sta_info "$mac" 2>/dev/null | grep -E 'in network|tx total bytes|rx data bytes|rate of last'; done; done`
	out, err := sysx.Command(ctx, "/usr/bin/ssh", apSSHArgs(script, 3)...).Output()
	if err != nil || len(out) == 0 {
		return make(map[string]apClientInfo), false
	}
	return parseAsusAiMeshPayload(site, string(out))
}

func fetchXiaomiAPTrafficd(parent context.Context) (map[string]apClientInfo, bool) {
	site := activeSite()
	if site.PrimaryAPSSHTarget() == "" {
		return make(map[string]apClientInfo), false
	}
	if _, err := os.Stat(apSSHKeyPath()); err != nil {
		return make(map[string]apClientInfo), false
	}
	if isAsusPrimaryAP(site) {
		return fetchAsusAPClients(parent, site)
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	script := `ubus call trafficd hw
echo "===IWASSOC==="
for i in wl0 wl1 wl16 wl17 wl5; do
echo "===IF:$i==="
iwinfo $i assoclist 2>/dev/null
done`
	out, err := sysx.Command(ctx, "/usr/bin/ssh", primaryAPArgs(script)...).Output()
	if err != nil || len(out) == 0 {
		return make(map[string]apClientInfo), false
	}

	rawStr := string(out)
	trafficPart := rawStr
	assocPart := ""
	if idx := strings.Index(rawStr, "===IWASSOC==="); idx != -1 {
		trafficPart = rawStr[:idx]
		assocPart = rawStr[idx+len("===IWASSOC==="):]
	}

	res, ok := parseTrafficdPayload(site, trafficPart)
	if !ok {
		return res, false
	}
	mergeIWAssocList(site, res, assocPart)
	return res, true
}

func isOwnMeshBSSID(mac string) bool {
	return activeSite().IsOwnRadioBSSID(mac)
}

type apStationSample struct {
	RSSIDbm    int
	NoiseDbm   int
	SNRDb      int
	TxPowerDbm int
	SSID       string
}

var (
	reSingleAssoc = regexp.MustCompile(`^([0-9A-Fa-f]{2}(?::[0-9A-Fa-f]{2}){5})\s+\S+\s+\S+\s+(-?\d+)\s*dBm\s+(-?\d+)\s*dBm\s+(\d+)\s+(\d+)M`)
	reSingleTxPwr = regexp.MustCompile(`Tx-Power:\s*(-?\d+)\s*dBm`)
	reSingleESSID = regexp.MustCompile(`ESSID:\s*"([^"]*)"`)
)

// fetchXiaomiAPSingleIfaceSample queries ONLY one whitelisted primary AP radio interface
// over the existing ControlMaster SSH session for fast Walk-Test sampling.
func fetchXiaomiAPSingleIfaceSample(parent context.Context, ifname, targetMAC string) (apStationSample, bool) {
	switch ifname {
	case "wl0", "wl1", "wl16", "wl17":
	default:
		return apStationSample{}, false
	}
	targetMAC = strings.ToUpper(strings.TrimSpace(targetMAC))
	if targetMAC == "" || activeSite().PrimaryAPSSHTarget() == "" {
		return apStationSample{}, false
	}
	if _, err := os.Stat(apSSHKeyPath()); err != nil {
		return apStationSample{}, false
	}
	ctx, cancel := context.WithTimeout(parent, 3500*time.Millisecond)
	defer cancel()
	script := "iwinfo " + ifname + " info 2>/dev/null\necho ===ASSOC===\niwinfo " + ifname + " assoclist 2>/dev/null"
	out, err := sysx.Command(ctx, "/usr/bin/ssh", primaryAPArgs(script)...).Output()
	if err != nil || len(out) == 0 {
		return apStationSample{}, false
	}
	raw := string(out)
	infoPart, assocPart := raw, ""
	if idx := strings.Index(raw, "===ASSOC==="); idx != -1 {
		infoPart = raw[:idx]
		assocPart = raw[idx+len("===ASSOC==="):]
	}
	var sample apStationSample
	if m := reSingleTxPwr.FindStringSubmatch(infoPart); len(m) >= 2 {
		sample.TxPowerDbm, _ = strconv.Atoi(m[1])
	}
	if m := reSingleESSID.FindStringSubmatch(infoPart); len(m) >= 2 {
		sample.SSID = m[1]
	}
	for _, line := range strings.Split(assocPart, "\n") {
		m := reSingleAssoc.FindStringSubmatch(strings.TrimSpace(line))
		if len(m) < 5 {
			continue
		}
		if strings.ToUpper(m[1]) != targetMAC {
			continue
		}
		rssi, _ := strconv.Atoi(m[2])
		noise, _ := strconv.Atoi(m[3])
		snr, _ := strconv.Atoi(m[4])
		if rssi < -98 || rssi > -15 {
			return apStationSample{}, false
		}
		sample.RSSIDbm = rssi
		sample.NoiseDbm = noise
		sample.SNRDb = snr
		return sample, true
	}
	return apStationSample{}, false
}

type radioScanEntry struct {
	freq int
	sig  int
}

var (
	reRadioESSID = regexp.MustCompile(`ESSID:\s*"([^"]*)"`)
	reRadioChan  = regexp.MustCompile(`Channel:\s*(\d+)\s*\(([^)]+)\)`)
	reRadioTxPwr = regexp.MustCompile(`Tx-Power:\s*(-?\d+)\s*dBm`)
	reRadioNoise = regexp.MustCompile(`Noise:\s*(-?\d+)\s*dBm`)
	reRadioRate  = regexp.MustCompile(`Bit Rate:\s*([0-9.]+)\s*MBit/s`)
	reRadioWidth = regexp.MustCompile(`^width:\s*(\d+)\s*MHz$`)
)

func applyRadioInfoLine(r *RadioTelemetry, trim string) {
	if m := reRadioESSID.FindStringSubmatch(trim); len(m) == 2 {
		r.SSID = m[1]
	}
	if m := reRadioChan.FindStringSubmatch(trim); len(m) == 3 {
		r.Channel, _ = strconv.Atoi(m[1])
		r.FreqGHz = strings.TrimSpace(m[2])
		if r.Channel > 14 {
			r.Band = "5 GHz"
		} else if r.Channel > 0 {
			r.Band = "2.4 GHz"
		}
	}
	if m := reRadioTxPwr.FindStringSubmatch(trim); len(m) == 2 {
		r.TxPowerDbm, _ = strconv.Atoi(m[1])
	}
	if m := reRadioNoise.FindStringSubmatch(trim); len(m) == 2 {
		r.NoiseFloorDbm, _ = strconv.Atoi(m[1])
	}
	if m := reRadioRate.FindStringSubmatch(trim); len(m) == 2 {
		r.MaxRateMbps, _ = strconv.ParseFloat(m[1], 64)
	}
	if m := reRadioWidth.FindStringSubmatch(trim); len(m) == 2 {
		r.WidthMHz, _ = strconv.Atoi(m[1])
	}
}

func parseXiaomiRadioSections(raw string) ([]string, map[string]*RadioTelemetry, []radioScanEntry, []radioScanEntry) {
	order := []string{"wl0", "wl1", "wl17"}
	byIf := make(map[string]*RadioTelemetry, 3)
	for _, ifn := range order {
		band := "2.4 GHz"
		if ifn == "wl0" {
			band = "5 GHz"
		}
		byIf[ifn] = &RadioTelemetry{Iface: ifn, Band: band, StrongestDbm: -100}
	}

	var scan24, scan5 []radioScanEntry
	mode := ""
	curIf := ""
	for _, line := range strings.Split(raw, "\n") {
		trim := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trim, "===IF:") && strings.HasSuffix(trim, "==="):
			mode = "if"
			curIf = strings.TrimSuffix(strings.TrimPrefix(trim, "===IF:"), "===")
			continue
		case strings.HasPrefix(trim, "===STAS:") && strings.HasSuffix(trim, "==="):
			mode = "stas"
			curIf = strings.TrimSuffix(strings.TrimPrefix(trim, "===STAS:"), "===")
			continue
		case trim == "===SCAN:24===":
			mode = "scan24"
			continue
		case trim == "===SCAN:5===":
			mode = "scan5"
			continue
		}
		switch mode {
		case "if":
			if r := byIf[curIf]; r != nil {
				applyRadioInfoLine(r, trim)
			}
		case "stas":
			if r := byIf[curIf]; r != nil {
				if n, err := strconv.Atoi(trim); err == nil {
					r.ClientsCount = n
				}
			}
		case "scan24", "scan5":
			f := strings.Fields(trim)
			if len(f) >= 3 && !isOwnMeshBSSID(f[0]) {
				freq, _ := strconv.Atoi(f[1])
				sigF, _ := strconv.ParseFloat(f[2], 64)
				sig := int(sigF)
				if sig == 0 {
					sig = -100
				}
				if mode == "scan24" {
					scan24 = append(scan24, radioScanEntry{freq: freq, sig: sig})
				} else {
					scan5 = append(scan5, radioScanEntry{freq: freq, sig: sig})
				}
			}
		}
	}
	return order, byIf, scan24, scan5
}

func wifiChannelToFreqMHz(ch int) int {
	if ch == 14 {
		return 2484
	}
	if ch >= 1 && ch <= 13 {
		return 2407 + ch*5
	}
	if ch >= 36 {
		return 5000 + ch*5
	}
	return 0
}

func finalizeRadioTelemetry(order []string, byIf map[string]*RadioTelemetry, scan24, scan5 []radioScanEntry) []RadioTelemetry {
	var result []RadioTelemetry
	for _, ifn := range order {
		r := byIf[ifn]
		if r.Channel == 0 && r.SSID == "" {
			continue
		}
		targetFreq := wifiChannelToFreqMHz(r.Channel)
		list := scan24
		if r.Band == "5 GHz" {
			list = scan5
		}
		totalExt := 0
		strongExt := 0
		strongest := -100
		for _, s := range list {
			if targetFreq == 0 || s.freq == targetFreq {
				totalExt++
				if s.sig >= -75 {
					strongExt++
				}
				if s.sig > strongest {
					strongest = s.sig
				}
			}
		}
		r.CoChannelExternal = totalExt
		r.StrongNeighbors = strongExt
		if totalExt > 0 {
			r.StrongestDbm = strongest
		} else {
			r.StrongestDbm = 0
		}
		result = append(result, *r)
	}
	return result
}

func same5GBlock(chA, chB, widthMHz int) bool {
	if chA <= 0 || chB <= 0 {
		return false
	}
	if chA == chB {
		return true
	}
	if widthMHz < 40 {
		return false
	}
	// Standard 5 GHz 80/160 MHz channel blocks.
	blocks80 := [][2]int{{36, 48}, {52, 64}, {100, 112}, {116, 128}, {132, 144}, {149, 161}}
	blocks160 := [][2]int{{36, 64}, {100, 128}}
	blocks := blocks80
	if widthMHz >= 160 {
		blocks = blocks160
	}
	for _, b := range blocks {
		if chA >= b[0] && chA <= b[1] && chB >= b[0] && chB <= b[1] {
			return true
		}
	}
	if widthMHz == 40 {
		return (chA-chB == 4 || chB-chA == 4) && same5GBlock(chA, chB, 80)
	}
	return false
}

func fetchAsusAPRadios(parent context.Context) ([]RadioTelemetry, bool) {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	script := `for ifc in eth7 eth6; do
echo "===IF:$ifc==="
wl -i $ifc status 2>/dev/null | grep -E '^(SSID:|	Chanspec:|	Primary channel:)'
echo "TXPWR:$(wl -i $ifc txpwr_target_max 2>/dev/null)"
echo "NOISE:$(wl -i $ifc noise 2>/dev/null)"
stas=$(wl -i $ifc assoclist 2>/dev/null | awk '{print $2}')
echo "STAS:$(echo "$stas" | grep -c ':')"
maxk=0
for m in $stas; do
  k=$(wl -i $ifc sta_info "$m" 2>/dev/null | awk '/rate of last (tx|rx) pkt:/ {for(i=1;i<=NF;i++) if($i=="kbps" && $(i-1)+0>m) m=$(i-1)+0} END{print m+0}')
  [ "${k:-0}" -gt "$maxk" ] && maxk=$k
done
echo "MAXKBPS:$maxk"
echo "===SCAN:$ifc==="
wl -i $ifc escanresults 2>/dev/null | awk '
/^SSID:/ {s=$0; sub(/^SSID:[[:space:]]*"/, "", s); sub(/"$/, "", s); r=0; ch=0; b=""}
/RSSI:/ {for(i=1;i<=NF;i++) if($i=="RSSI:") r=$(i+1)}
/^BSSID:/ {b=$2}
/Primary channel:/ {ch=$3; if(b!="") print b "\t" ch "\t" r "\t" s}
'
done`
	out, err := sysx.Command(ctx, "/usr/bin/ssh", apSSHArgs(script, 3)...).Output()
	if err != nil || len(out) == 0 {
		return nil, false
	}
	order := []string{"eth7", "eth6"}
	byIf := map[string]*RadioTelemetry{
		"eth7": {Iface: "eth7", Band: "5 GHz"},
		"eth6": {Iface: "eth6", Band: "2.4 GHz"},
	}
	type asusScanRow struct {
		bssid string
		ch    int
		rssi  int
		ssid  string
	}
	scansByIf := map[string][]asusScanRow{}
	curIf := ""
	inScan := false
	for _, line := range strings.Split(string(out), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "===IF:") && strings.HasSuffix(trim, "===") {
			curIf = strings.TrimSuffix(strings.TrimPrefix(trim, "===IF:"), "===")
			inScan = false
			continue
		}
		if strings.HasPrefix(trim, "===SCAN:") && strings.HasSuffix(trim, "===") {
			curIf = strings.TrimSuffix(strings.TrimPrefix(trim, "===SCAN:"), "===")
			inScan = true
			continue
		}
		r := byIf[curIf]
		if r == nil {
			continue
		}
		if inScan {
			parts := strings.SplitN(line, "\t", 4)
			if len(parts) >= 3 {
				bssid := strings.ToUpper(strings.TrimSpace(parts[0]))
				ch, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
				rssi, _ := strconv.Atoi(strings.TrimSpace(parts[2]))
				ssid := ""
				if len(parts) == 4 {
					ssid = strings.TrimSpace(parts[3])
				}
				if bssid != "" && ch > 0 {
					scansByIf[curIf] = append(scansByIf[curIf], asusScanRow{bssid: bssid, ch: ch, rssi: rssi, ssid: ssid})
				}
			}
			continue
		}
		if m := reAsusSSID.FindStringSubmatch(trim); len(m) == 2 {
			r.SSID = m[1]
		} else if m := reAsusChanspec.FindStringSubmatch(trim); len(m) == 3 {
			r.Band = m[1] + " GHz"
			r.WidthMHz, _ = strconv.Atoi(m[2])
		} else if m := reAsusPrimaryCh.FindStringSubmatch(trim); len(m) == 2 {
			r.Channel, _ = strconv.Atoi(m[1])
			if mhz := wifiChannelToFreqMHz(r.Channel); mhz > 0 {
				r.FreqGHz = strconv.FormatFloat(float64(mhz)/1000.0, 'f', 3, 64) + " GHz"
			}
		} else if strings.HasPrefix(trim, "TXPWR:") {
			rawVal := strings.TrimPrefix(trim, "TXPWR:")
			if idx := strings.Index(rawVal, "):"); idx != -1 {
				rawVal = rawVal[idx+2:]
			}
			if m := reAsusFirstNum.FindStringSubmatch(rawVal); len(m) == 2 {
				if v, err := strconv.ParseFloat(m[1], 64); err == nil {
					r.TxPowerDbm = int(v)
				}
			}
		} else if strings.HasPrefix(trim, "NOISE:") {
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trim, "NOISE:"))); err == nil {
				r.NoiseFloorDbm = n
			}
		} else if strings.HasPrefix(trim, "STAS:") {
			if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trim, "STAS:"))); err == nil {
				r.ClientsCount = n
			}
		} else if strings.HasPrefix(trim, "MAXKBPS:") {
			if kbps, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimPrefix(trim, "MAXKBPS:")), 64); err == nil && kbps > 0 {
				r.MaxRateMbps = round1(kbps / 1000.0)
			}
		}
	}
	ownSSIDs := make(map[string]bool)
	for _, r := range byIf {
		if r.SSID != "" {
			ownSSIDs[r.SSID] = true
		}
	}
	var res []RadioTelemetry
	for _, ifn := range order {
		r := byIf[ifn]
		if r == nil || (r.SSID == "" && r.Channel == 0) {
			continue
		}
		totalExt := 0
		strongExt := 0
		strongest := -100
		for _, s := range scansByIf[ifn] {
			if isOwnMeshBSSID(s.bssid) || (s.ssid != "" && ownSSIDs[s.ssid]) {
				continue
			}
			overlap := false
			if r.Band == "5 GHz" {
				overlap = same5GBlock(r.Channel, s.ch, r.WidthMHz)
			} else {
				diff := r.Channel - s.ch
				if diff < 0 {
					diff = -diff
				}
				overlap = diff <= 2
			}
			if overlap {
				totalExt++
				if s.rssi >= -75 {
					strongExt++
				}
				if s.rssi > strongest {
					strongest = s.rssi
				}
			}
		}
		r.CoChannelExternal = totalExt
		r.StrongNeighbors = strongExt
		if totalExt > 0 {
			r.StrongestDbm = strongest
		}
		res = append(res, *r)
	}
	return res, len(res) > 0
}

func fetchXiaomiAPRadios(parent context.Context) ([]RadioTelemetry, bool) {
	site := activeSite()
	if site.PrimaryAPSSHTarget() == "" {
		return nil, false
	}
	if _, err := os.Stat(apSSHKeyPath()); err != nil {
		return nil, false
	}
	if isAsusPrimaryAP(site) {
		return fetchAsusAPRadios(parent)
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	script := `for i in wl0 wl1 wl17; do
echo "===IF:$i==="
iwinfo $i info 2>/dev/null
iw dev $i info 2>/dev/null | grep -o 'width: [0-9]* MHz'
echo "===STAS:$i==="
iwinfo $i assoclist 2>/dev/null | grep -c dBm
done
echo "===SCAN:24==="
iw dev wl1 scan dump 2>/dev/null | awk '/^BSS / {b=$2; f=0; s=-100} /freq:/ {f=$2} /signal:/ {s=$2; print b, f, s}'
echo "===SCAN:5==="
iw dev wl0 scan dump 2>/dev/null | awk '/^BSS / {b=$2; f=0; s=-100} /freq:/ {f=$2} /signal:/ {s=$2; print b, f, s}'`
	out, err := sysx.Command(ctx, "/usr/bin/ssh", apSSHArgs(script, 3)...).Output()
	if err != nil || len(out) == 0 {
		return nil, false
	}

	order, byIf, scan24, scan5 := parseXiaomiRadioSections(string(out))
	result := finalizeRadioTelemetry(order, byIf, scan24, scan5)
	if len(result) == 0 {
		return nil, false
	}
	return result, true
}

func (a *Agent) refreshRadios(force bool) ([]RadioTelemetry, string) {
	a.wireless.radiosMu.Lock()
	defer a.wireless.radiosMu.Unlock()
	a.wireless.mu.Lock()
	if !force && len(a.wireless.cachedRadios) > 0 && time.Since(a.wireless.radiosChecked) < 5*time.Minute {
		cp := append([]RadioTelemetry(nil), a.wireless.cachedRadios...)
		ts := a.wireless.radiosUpdatedAt
		a.wireless.mu.Unlock()
		return cp, ts
	}
	a.wireless.mu.Unlock()

	radios, ok := fetchXiaomiAPRadios(a.life.ctx)
	a.wireless.mu.Lock()
	a.wireless.radiosChecked = time.Now()
	var apSnap map[string]apClientInfo
	if ok {
		a.wireless.cachedRadios = radios
		a.wireless.radiosSampled = a.wireless.radiosChecked
		a.wireless.radiosUpdatedAt = a.wireless.radiosSampled.In(cstZone).Format("15:04:05")
		apSnap = make(map[string]apClientInfo, len(a.wireless.apClients))
		for k, v := range a.wireless.apClients {
			apSnap[k] = v
		}
	}
	res := append([]RadioTelemetry(nil), a.wireless.cachedRadios...)
	updated := a.wireless.radiosUpdatedAt
	a.wireless.mu.Unlock()
	if ok && a.sub.radioHistory != nil {
		a.sub.radioHistory.Record(time.Now(), radios, apSnap)
	}
	return res, updated
}
