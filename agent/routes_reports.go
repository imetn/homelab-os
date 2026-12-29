package main

import (
	"context"
	"errors"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/svcdb"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type reportsRoutes struct{ a *Agent }

func (h reportsRoutes) register(mux *http.ServeMux) {
	a := h.a
	mux.HandleFunc("/api/v1/analytics/traffic", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		window := strings.TrimSpace(r.URL.Query().Get("window"))
		clientFilter := strings.TrimSpace(r.URL.Query().Get("client"))
		macFilter := strings.TrimSpace(r.URL.Query().Get("mac"))
		proxyFilter := strings.TrimSpace(r.URL.Query().Get("proxy"))
		scope := strings.TrimSpace(r.URL.Query().Get("scope"))
		a.clients.mu.Lock()
		ipNames := a.clients.ipToName
		ipMacs := a.clients.ipToMac
		macV4 := a.clients.macToIPv4
		a.clients.mu.Unlock()
		encoded := a.sub.traffic.QueryJSON(r.Context(), window, clientFilter, macFilter, proxyFilter, scope, ipNames, ipMacs, macV4)
		if r.Context().Err() != nil {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(encoded)
	})

	mux.HandleFunc("/api/v1/security/radar", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		if a.sub.traffic == nil {
			writeJSON(w, map[string]any{"ok": false, "error": "analytics not initialized"})
			return
		}
		window := strings.TrimSpace(r.URL.Query().Get("window"))
		a.clients.mu.Lock()
		ipNames := a.clients.ipToName
		ipMacs := a.clients.ipToMac
		macV4 := a.clients.macToIPv4
		a.clients.mu.Unlock()
		var vendors map[string]IPVendorInfo
		var scanning bool
		var lastScan int64
		if a.sub.ipVendors != nil {
			vendors, scanning, lastScan = a.sub.ipVendors.Snapshot()
		}
		var liveConns map[string]int
		if summary := a.sub.traffic.LatestSummary(); summary != nil {
			liveConns = summary.ConnsByIP
		}
		radarCtx, radarCancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer radarCancel()
		res := a.sub.traffic.BuildSecurityRadar(radarCtx, window, ipNames, ipMacs, macV4, vendors, scanning, lastScan, liveConns)
		if radarCtx.Err() != nil || !res.OK {
			return
		}
		writeJSON(w, res)
	})

	mux.HandleFunc("/api/v1/clients/audit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
			return
		}
		mac := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("mac")))
		ip := strings.TrimSpace(r.URL.Query().Get("ip"))
		window := strings.TrimSpace(r.URL.Query().Get("window"))
		if window == "" {
			window = "24h"
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		fromUnix, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("from")), 10, 64)
		toUnix, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("to")), 10, 64)
		var dur time.Duration
		switch window {
		case "1h":
			dur = 1 * time.Hour
		case "6h":
			dur = 6 * time.Hour
		case "7d":
			dur = 7 * 24 * time.Hour
		case "30d":
			dur = 30 * 24 * time.Hour
		case "90d":
			dur = 90 * 24 * time.Hour
		default:
			window = "24h"
			dur = 24 * time.Hour
		}
		sinceUnix := time.Now().Add(-dur).Unix()
		a.clients.mu.Lock()
		ipMacs := a.clients.ipToMac
		macV4 := a.clients.macToIPv4
		a.clients.mu.Unlock()
		if mac == "" && ip != "" {
			mac = ipMacs[ip]
		}
		events, meta := a.sub.audit.QueryEvents(mac, ip, sinceUnix, 200)
		timeline, truncated, archiveErr := a.sub.traffic.clientTimeline(r.Context(), mac, ip, window, q, ipMacs, macV4, fromUnix, toUnix)
		if r.Context().Err() != nil {
			return
		}
		if errors.Is(archiveErr, errHistoryBudget) {
			writeAPIError(w, http.StatusUnprocessableEntity, httpx.CodeHistoryBudgetExceeded, "历史数据量过大，请缩短查询时段")
			return
		}
		if archiveErr != nil {
			log.Printf("reports: client audit archive error: %v", archiveErr)
			writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "历史归档不完整")
			return
		}
		storage := a.sub.traffic.StorageStats(a.sub.audit.StorageBytes())
		var services map[string]svcdb.ServiceInfo
		if a.sub.svcClassifier != nil && len(timeline) > 0 {
			hosts := make([]string, 0, len(timeline)*4)
			for _, slot := range timeline {
				for _, dom := range slot.Domains {
					if dom.Host != "" {
						hosts = append(hosts, dom.Host)
					}
				}
			}
			services = a.sub.svcClassifier.ClassifyHosts(hosts)
		}
		writeJSON(w, map[string]any{
			"ok":            true,
			"window":        window,
			"mac":           mac,
			"ip":            ip,
			"retentionDays": auditRetentionDays,
			"meta":          meta,
			"events":        events,
			"timeline":      timeline, "timelineTruncated": truncated,
			"services": services,
			"storage":  storage,
		})
	})

	mux.HandleFunc("/api/v1/service-rules", h.handleServiceRules)
}

func (h reportsRoutes) handleServiceRules(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if a.sub.svcClassifier == nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "服务归类引擎未初始化")
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{
			"ok":        true,
			"overrides": a.sub.svcClassifier.ListOverrides(),
			"sources":   a.sub.svcClassifier.GetSources(),
			"status":    a.sub.svcClassifier.Status(),
		})
	case http.MethodPost:
		var req struct {
			Action          string `json:"action"` // upsert (default) | delete | save_sources | sync_sources
			Pattern         string `json:"pattern"`
			ServiceID       string `json:"serviceId"`
			Name            string `json:"name"`
			Category        string `json:"category"`
			IconHost        string `json:"iconHost"`
			GeoSiteURL      string `json:"geositeUrl"`
			ASNURL          string `json:"asnUrl"`
			AutoUpdateHours int    `json:"autoUpdateHours"`
		}
		if err := decodeJSONBody(w, r, &req, 16384); err != nil {
			writeDecodeJSONError(w, err, "规则参数格式错误")
			return
		}
		action := strings.ToLower(strings.TrimSpace(req.Action))
		switch action {
		case "save_sources":
			if err := a.sub.svcClassifier.SaveSources(svcdb.SourceConfig{
				GeoSiteURL:      req.GeoSiteURL,
				ASNURL:          req.ASNURL,
				AutoUpdateHours: req.AutoUpdateHours,
			}); err != nil {
				writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
				return
			}
			a.recordAudit("service_rules", "info", "更新服务归类订阅源配置", ms{"geositeUrl": req.GeoSiteURL, "asnUrl": req.ASNURL})
			writeJSON(w, map[string]any{
				"ok":        true,
				"overrides": a.sub.svcClassifier.ListOverrides(),
				"sources":   a.sub.svcClassifier.GetSources(),
				"status":    a.sub.svcClassifier.Status(),
			})
			return
		case "sync_sources":
			syncRes := a.sub.svcClassifier.SyncSources(r.Context())
			a.recordAudit("service_rules", "info", "同步服务归类规则库", ms{"geositeOk": strconv.FormatBool(syncRes.GeoSiteOK), "asnOk": strconv.FormatBool(syncRes.ASNOK)})
			writeJSON(w, map[string]any{
				"ok":        syncRes.GeoSiteOK || syncRes.ASNOK,
				"sync":      syncRes,
				"overrides": a.sub.svcClassifier.ListOverrides(),
				"sources":   a.sub.svcClassifier.GetSources(),
				"status":    a.sub.svcClassifier.Status(),
			})
			return
		case "delete":
			if err := a.sub.svcClassifier.DeleteOverride(req.Pattern); err != nil {
				writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
				return
			}
			a.recordAudit("service_rules", "info", "删除自定义服务归类规则", ms{"pattern": req.Pattern})
		default:
			if err := a.sub.svcClassifier.UpsertOverride(svcdb.OverrideRule{
				Pattern:   req.Pattern,
				ServiceID: req.ServiceID,
				Name:      req.Name,
				Category:  req.Category,
				IconHost:  req.IconHost,
			}); err != nil {
				writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
				return
			}
			a.recordAudit("service_rules", "info", "保存自定义服务归类规则", ms{"pattern": req.Pattern, "name": req.Name})
		}
		writeJSON(w, map[string]any{
			"ok":        true,
			"overrides": a.sub.svcClassifier.ListOverrides(),
			"sources":   a.sub.svcClassifier.GetSources(),
			"status":    a.sub.svcClassifier.Status(),
		})
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
	}
}
