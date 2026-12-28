package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	pveHTTPClient = &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	rePVEPkgWatt = regexp.MustCompile(`pkgwatt:([0-9]+(?:\.[0-9]+)?)`)
)

func pveGetJSON(ctx context.Context, baseURL, token, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+token)
	resp, err := pveHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return http.ErrNotSupported
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func readPVELive() *PVETelemetry {
	baseURL := strings.TrimSpace(os.Getenv("PVE_URL"))
	token := strings.TrimSpace(os.Getenv("PVE_TOKEN"))
	node := strings.TrimSpace(os.Getenv("PVE_NODE"))
	if baseURL == "" || token == "" {
		return nil
	}
	if node == "" {
		node = "pve"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()

	var statusResp struct {
		Data struct {
			CPU     float64 `json:"cpu"`
			Uptime  int64   `json:"uptime"`
			CPUFreq string  `json:"cpuFreq"`
			CPUInfo struct {
				CPUs int `json:"cpus"`
			} `json:"cpuinfo"`
			Memory struct {
				Used  float64 `json:"used"`
				Total float64 `json:"total"`
			} `json:"memory"`
		} `json:"data"`
	}
	if err := pveGetJSON(ctx, baseURL, token, "/api2/json/nodes/"+node+"/status", &statusResp); err != nil {
		return &PVETelemetry{Online: false, Node: node}
	}

	out := &PVETelemetry{
		Online:     true,
		Node:       node,
		CPUPct:     round1(statusResp.Data.CPU * 100),
		CPUCores:   statusResp.Data.CPUInfo.CPUs,
		MemUsedGB:  round2(statusResp.Data.Memory.Used / (1024 * 1024 * 1024)),
		MemTotalGB: round2(statusResp.Data.Memory.Total / (1024 * 1024 * 1024)),
		UptimeSec:  statusResp.Data.Uptime,
	}
	if m := rePVEPkgWatt.FindStringSubmatch(statusResp.Data.CPUFreq); len(m) == 2 {
		if w, err := strconv.ParseFloat(m[1], 64); err == nil && w > 0 {
			val := round1(w)
			out.PowerW = &val
		}
	}

	type rawGuest struct {
		VMID   int     `json:"vmid"`
		Name   string  `json:"name"`
		Status string  `json:"status"`
		CPU    float64 `json:"cpu"`
		CPUs   int     `json:"cpus"`
		Mem    float64 `json:"mem"`
		MaxMem float64 `json:"maxmem"`
		Uptime int64   `json:"uptime"`
	}
	fetchGuests := func(kind string) {
		var resp struct {
			Data []rawGuest `json:"data"`
		}
		if err := pveGetJSON(ctx, baseURL, token, "/api2/json/nodes/"+node+"/"+kind, &resp); err != nil {
			return
		}
		for _, g := range resp.Data {
			guestIP := ""
			if kind == "lxc" && g.Status == "running" {
				var ifResp struct {
					Data []struct {
						Name string `json:"name"`
						Inet string `json:"inet"`
					} `json:"data"`
				}
				if pveGetJSON(ctx, baseURL, token, "/api2/json/nodes/"+node+"/lxc/"+strconv.Itoa(g.VMID)+"/interfaces", &ifResp) == nil {
					for _, iface := range ifResp.Data {
						if iface.Name == "lo" || iface.Inet == "" {
							continue
						}
						ip := iface.Inet
						if idx := strings.IndexByte(ip, '/'); idx != -1 {
							ip = ip[:idx]
						}
						guestIP = ip
						break
					}
				}
			}
			out.Guests = append(out.Guests, PVEGuestTelemetry{
				VMID:      g.VMID,
				Type:      kind,
				Name:      g.Name,
				Status:    g.Status,
				IP:        guestIP,
				CPUPct:    round1(g.CPU * 100),
				CPUs:      g.CPUs,
				MemUsedGB: round2(g.Mem / (1024 * 1024 * 1024)),
				MemMaxGB:  round2(g.MaxMem / (1024 * 1024 * 1024)),
				UptimeSec: g.Uptime,
			})
		}
	}
	fetchGuests("qemu")
	fetchGuests("lxc")

	sort.Slice(out.Guests, func(i, j int) bool {
		ri := out.Guests[i].Status == "running"
		rj := out.Guests[j].Status == "running"
		if ri != rj {
			return ri
		}
		return out.Guests[i].VMID < out.Guests[j].VMID
	})
	return out
}
