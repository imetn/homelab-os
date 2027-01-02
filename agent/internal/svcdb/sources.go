package svcdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	DefaultGeoSiteURL = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat"
	DefaultASNURL     = "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/GeoLite2-ASN.mmdb"
	sourcesFilename   = "service-sources.json"
	maxGeoFileBytes   = 64 * 1024 * 1024
)

var fallbackGeoSitePaths = []string{
	"/etc/nikki/run/GeoSite.dat",
	"/etc/openclash/GeoSite.dat",
	"/etc/mihomo/GeoSite.dat",
}

var fallbackASNPaths = []string{
	"/etc/nikki/run/ASN.mmdb",
	"/etc/openclash/ASN.mmdb",
	"/etc/mihomo/ASN.mmdb",
}

// SourceConfig persists user-configurable GeoSite/ASN subscription URLs and auto-update cadence.
type SourceConfig struct {
	GeoSiteURL      string `json:"geositeUrl"`
	ASNURL          string `json:"asnUrl"`
	AutoUpdateHours int    `json:"autoUpdateHours"` // 0=off, 24=daily, 168=weekly
}

// SyncResult reports the outcome of a manual or scheduled subscription sync.
type SyncResult struct {
	GeoSiteOK    bool   `json:"geositeOk"`
	GeoSiteError string `json:"geositeError,omitempty"`
	ASNOK        bool   `json:"asnOk"`
	ASNError     string `json:"asnError,omitempty"`
}

func defaultSourceConfig() SourceConfig {
	return SourceConfig{
		GeoSiteURL:      DefaultGeoSiteURL,
		ASNURL:          DefaultASNURL,
		AutoUpdateHours: 168,
	}
}

func (c *Classifier) sourcesPath() string {
	if c.dataDir == "" {
		return ""
	}
	return filepath.Join(c.dataDir, sourcesFilename)
}

func (c *Classifier) managedGeoSitePath() string {
	if c.dataDir == "" {
		return ""
	}
	return filepath.Join(c.dataDir, "geo", "GeoSite.dat")
}

func (c *Classifier) managedASNPath() string {
	if c.dataDir == "" {
		return ""
	}
	return filepath.Join(c.dataDir, "geo", "ASN.mmdb")
}

func (c *Classifier) loadSourcesLocked() {
	c.sources = defaultSourceConfig()
	p := c.sourcesPath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var cfg SourceConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return
	}
	if strings.TrimSpace(cfg.GeoSiteURL) != "" {
		c.sources.GeoSiteURL = strings.TrimSpace(cfg.GeoSiteURL)
	}
	if strings.TrimSpace(cfg.ASNURL) != "" {
		c.sources.ASNURL = strings.TrimSpace(cfg.ASNURL)
	}
	if cfg.AutoUpdateHours >= 0 {
		c.sources.AutoUpdateHours = cfg.AutoUpdateHours
	}
}

func (c *Classifier) saveSourcesLocked() error {
	p := c.sourcesPath()
	if p == "" {
		return errors.New("data dir not configured")
	}
	raw, err := json.MarshalIndent(c.sources, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (c *Classifier) GetSources() SourceConfig {
	if c == nil {
		return defaultSourceConfig()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sources
}

func (c *Classifier) SaveSources(cfg SourceConfig) error {
	if c == nil {
		return errors.New("classifier unavailable")
	}
	gs := strings.TrimSpace(cfg.GeoSiteURL)
	asn := strings.TrimSpace(cfg.ASNURL)
	if gs != "" && !strings.HasPrefix(gs, "http://") && !strings.HasPrefix(gs, "https://") {
		return errors.New("GeoSite URL 必须以 http:// 或 https:// 开头")
	}
	if asn != "" && !strings.HasPrefix(asn, "http://") && !strings.HasPrefix(asn, "https://") {
		return errors.New("ASN URL 必须以 http:// 或 https:// 开头")
	}
	if cfg.AutoUpdateHours < 0 || cfg.AutoUpdateHours > 24*90 {
		return errors.New("自动更新周期无效")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gs != "" {
		c.sources.GeoSiteURL = gs
	}
	if asn != "" {
		c.sources.ASNURL = asn
	}
	c.sources.AutoUpdateHours = cfg.AutoUpdateHours
	return c.saveSourcesLocked()
}

func (c *Classifier) resolveCandidatePath(managed string, fallbacks []string) (string, os.FileInfo) {
	if managed != "" {
		if st, err := os.Stat(managed); err == nil && st.Size() > 0 {
			return managed, st
		}
	}
	for _, p := range fallbacks {
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return p, st
		}
	}
	return "", nil
}

// SyncSources downloads GeoSite.dat and ASN.mmdb from the configured URLs into
// <dataDir>/geo/, validates each file before swapping it atomically, and reloads memory indexes.
func (c *Classifier) SyncSources(ctx context.Context) SyncResult {
	var res SyncResult
	if c == nil || c.dataDir == "" {
		res.GeoSiteError = "dataDir 未配置"
		res.ASNError = "dataDir 未配置"
		return res
	}
	cfg := c.GetSources()
	geoDir := filepath.Join(c.dataDir, "geo")
	if err := os.MkdirAll(geoDir, 0o755); err != nil {
		res.GeoSiteError = err.Error()
		res.ASNError = err.Error()
		return res
	}

	if cfg.GeoSiteURL != "" {
		dst := c.managedGeoSitePath()
		tmp := dst + ".tmp"
		if err := downloadToFile(ctx, cfg.GeoSiteURL, tmp); err != nil {
			res.GeoSiteError = err.Error()
		} else if idx, err := loadGeoSiteFile(tmp); err != nil || idx == nil || idx.rules == 0 {
			_ = os.Remove(tmp)
			if err != nil {
				res.GeoSiteError = fmt.Sprintf("校验失败: %v", err)
			} else {
				res.GeoSiteError = "下载的 GeoSite.dat 未包含有效规则"
			}
		} else if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			res.GeoSiteError = err.Error()
		} else {
			res.GeoSiteOK = true
		}
	}

	if cfg.ASNURL != "" {
		dst := c.managedASNPath()
		tmp := dst + ".tmp"
		if err := downloadToFile(ctx, cfg.ASNURL, tmp); err != nil {
			res.ASNError = err.Error()
		} else if db, err := openASNFile(tmp); err != nil {
			_ = os.Remove(tmp)
			res.ASNError = fmt.Sprintf("MMDB 校验失败: %v", err)
		} else {
			db.close()
			if err := os.Rename(tmp, dst); err != nil {
				_ = os.Remove(tmp)
				res.ASNError = err.Error()
			} else {
				res.ASNOK = true
			}
		}
	}

	c.mu.Lock()
	c.lastSyncAt = time.Now()
	var errs []string
	if res.GeoSiteError != "" {
		errs = append(errs, "GeoSite: "+res.GeoSiteError)
	}
	if res.ASNError != "" {
		errs = append(errs, "ASN: "+res.ASNError)
	}
	c.lastSyncErr = strings.Join(errs, "; ")
	c.refreshExternalLocked(true)
	c.mu.Unlock()
	return res
}

func downloadToFile(ctx context.Context, rawURL, dst string) error {
	reqCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "homelab-agent/1.0")
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, maxGeoFileBytes))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(dst)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dst)
		return closeErr
	}
	if n < 1024 {
		_ = os.Remove(dst)
		return fmt.Errorf("文件过小 (%d B)", n)
	}
	return nil
}

func (c *Classifier) startAutoSyncLoop() {
	if c.dataDir == "" {
		return
	}
	stop := make(chan struct{})
	c.stopCh = stop
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("svcdb: auto-sync panic recovered: %v", r)
			}
		}()
		// Initial delayed check 30s after startup so boot stays fast.
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-stop:
				return
			case <-timer.C:
				c.maybeAutoSync()
				timer.Reset(6 * time.Hour)
			}
		}
	}()
}

func (c *Classifier) maybeAutoSync() {
	c.mu.RLock()
	hours := c.sources.AutoUpdateHours
	gsLoaded := c.geosite != nil
	asnLoaded := c.asn != nil
	gsAge := time.Since(c.geositeMod)
	asnAge := time.Since(c.asnMod)
	c.mu.RUnlock()

	if hours <= 0 {
		return
	}
	maxAge := time.Duration(hours) * time.Hour
	if !gsLoaded || !asnLoaded || gsAge > maxAge || asnAge > maxAge {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		c.SyncSources(ctx)
	}
}
