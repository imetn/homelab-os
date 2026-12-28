package svcdb

import (
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	DefaultGeoSitePath = "/etc/nikki/run/GeoSite.dat"
	DefaultASNPath     = "/etc/nikki/run/ASN.mmdb"
	overridesFilename  = "service-overrides.json"
	reloadCheckMin     = 60 * time.Second
)

// ServiceInfo is the resolved service identity returned to the frontend.
type ServiceInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	IconHost string `json:"iconHost,omitempty"`
	Source   string `json:"source"` // custom | geosite | asn
}

// OverrideRule is a user-defined custom mapping persisted in service-overrides.json.
// Pattern supports: exact domain ("example.com"), suffix (".example.com"),
// single IP ("1.2.3.4"), or CIDR ("1.2.3.0/24").
type OverrideRule struct {
	Pattern   string `json:"pattern"`
	ServiceID string `json:"serviceId"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	IconHost  string `json:"iconHost,omitempty"`
}

// Status reports live health and rule counts for the three classification layers.
type Status struct {
	CustomCount    int    `json:"customCount"`
	GeoSiteLoaded  bool   `json:"geositeLoaded"`
	GeoSitePath    string `json:"geositePath,omitempty"`
	GeoSiteCodes   int    `json:"geositeCodes"`
	GeoSiteRules   int    `json:"geositeRules"`
	GeoSiteUpdated string `json:"geositeUpdated,omitempty"`
	ASNLoaded      bool   `json:"asnLoaded"`
	ASNPath        string `json:"asnPath,omitempty"`
	ASNUpdated     string `json:"asnUpdated,omitempty"`
	LastSyncAt     string `json:"lastSyncAt,omitempty"`
	LastSyncError  string `json:"lastSyncError,omitempty"`
}

type compiledOverride struct {
	rule    OverrideRule
	pattern string
	isSuff  bool
	prefix  netip.Prefix
	hasPfx  bool
}

// Classifier provides 3-tier dynamic host classification:
// 1. Custom user overrides (service-overrides.json, hot-editable via API)
// 2. GeoSite.dat (auto-reloaded when Nikki updates /etc/nikki/run/GeoSite.dat)
// 3. ASN.mmdb (auto-reloaded when Nikki updates /etc/nikki/run/ASN.mmdb)
type Classifier struct {
	dataDir string

	mu            sync.RWMutex
	overrides     []compiledOverride
	sources       SourceConfig
	geosite       *geositeIndex
	geositePath   string
	geositeMod    time.Time
	asn           *asnDB
	asnPath       string
	asnMod        time.Time
	lastCheckTime time.Time
	lastSyncAt    time.Time
	lastSyncErr   string
	stopCh        chan struct{}
}

func New(dataDir string) *Classifier {
	c := &Classifier{
		dataDir: strings.TrimSpace(dataDir),
	}
	c.loadSourcesLocked()
	c.loadOverridesLocked()
	c.refreshExternalLocked(true)
	c.startAutoSyncLoop()
	return c
}

func (c *Classifier) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopCh != nil {
		close(c.stopCh)
		c.stopCh = nil
	}
	if c.asn != nil {
		c.asn.close()
		c.asn = nil
	}
}

func (c *Classifier) maybeRefresh() {
	c.mu.RLock()
	due := time.Since(c.lastCheckTime) >= reloadCheckMin
	c.mu.RUnlock()
	if !due {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.lastCheckTime) < reloadCheckMin {
		return
	}
	c.refreshExternalLocked(false)
}

func (c *Classifier) refreshExternalLocked(force bool) {
	c.lastCheckTime = time.Now()
	if p, st := c.resolveCandidatePath(c.managedGeoSitePath(), fallbackGeoSitePaths); p != "" && st != nil {
		if force || c.geosite == nil || p != c.geositePath || !st.ModTime().Equal(c.geositeMod) {
			if idx, err := loadGeoSiteFile(p); err == nil {
				c.geosite = idx
				c.geositePath = p
				c.geositeMod = st.ModTime()
			}
		}
	}
	if p, st := c.resolveCandidatePath(c.managedASNPath(), fallbackASNPaths); p != "" && st != nil {
		if force || c.asn == nil || p != c.asnPath || !st.ModTime().Equal(c.asnMod) {
			if db, err := openASNFile(p); err == nil {
				if c.asn != nil {
					c.asn.close()
				}
				c.asn = db
				c.asnPath = p
				c.asnMod = st.ModTime()
			}
		}
	}
}

func (c *Classifier) overridesPath() string {
	if c.dataDir == "" {
		return ""
	}
	return filepath.Join(c.dataDir, overridesFilename)
}

func compileOverride(r OverrideRule) compiledOverride {
	pat := strings.ToLower(strings.TrimSpace(r.Pattern))
	co := compiledOverride{rule: r, pattern: pat}
	if strings.HasPrefix(pat, ".") {
		co.isSuff = true
		co.pattern = strings.TrimPrefix(pat, ".")
		return co
	}
	if pfx, err := netip.ParsePrefix(pat); err == nil {
		co.prefix = pfx.Masked()
		co.hasPfx = true
		return co
	}
	if ip, err := netip.ParseAddr(pat); err == nil {
		ip = ip.Unmap()
		bits := 32
		if ip.Is6() {
			bits = 128
		}
		co.prefix = netip.PrefixFrom(ip, bits)
		co.hasPfx = true
	}
	return co
}

func (c *Classifier) loadOverridesLocked() {
	p := c.overridesPath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var rules []OverrideRule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return
	}
	compiled := make([]compiledOverride, 0, len(rules))
	for _, r := range rules {
		if strings.TrimSpace(r.Pattern) == "" || strings.TrimSpace(r.Name) == "" {
			continue
		}
		compiled = append(compiled, compileOverride(r))
	}
	c.overrides = compiled
}

func (c *Classifier) saveOverridesLocked() error {
	p := c.overridesPath()
	if p == "" {
		return errors.New("data dir not configured")
	}
	rules := make([]OverrideRule, 0, len(c.overrides))
	for _, co := range c.overrides {
		rules = append(rules, co.rule)
	}
	raw, err := json.MarshalIndent(rules, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (c *Classifier) ListOverrides() []OverrideRule {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]OverrideRule, 0, len(c.overrides))
	for _, co := range c.overrides {
		out = append(out, co.rule)
	}
	return out
}

func (c *Classifier) Status() Status {
	if c == nil {
		return Status{}
	}
	c.maybeRefresh()
	c.mu.RLock()
	defer c.mu.RUnlock()
	st := Status{
		CustomCount:   len(c.overrides),
		GeoSiteLoaded: c.geosite != nil,
		GeoSitePath:   c.geositePath,
		ASNLoaded:     c.asn != nil,
		ASNPath:       c.asnPath,
		LastSyncError: c.lastSyncErr,
	}
	if c.geosite != nil {
		st.GeoSiteCodes = c.geosite.codes
		st.GeoSiteRules = c.geosite.rules
	}
	if !c.geositeMod.IsZero() {
		st.GeoSiteUpdated = c.geositeMod.Format(time.RFC3339)
	}
	if !c.asnMod.IsZero() {
		st.ASNUpdated = c.asnMod.Format(time.RFC3339)
	}
	if !c.lastSyncAt.IsZero() {
		st.LastSyncAt = c.lastSyncAt.Format(time.RFC3339)
	}
	return st
}

func (c *Classifier) UpsertOverride(rule OverrideRule) error {
	if c == nil {
		return errors.New("classifier unavailable")
	}
	rule.Pattern = strings.ToLower(strings.TrimSpace(rule.Pattern))
	rule.Name = strings.TrimSpace(rule.Name)
	rule.Category = strings.TrimSpace(rule.Category)
	rule.ServiceID = strings.TrimSpace(rule.ServiceID)
	rule.IconHost = strings.TrimSpace(rule.IconHost)
	if rule.Pattern == "" || rule.Name == "" {
		return errors.New("pattern and name are required")
	}
	if rule.Category == "" {
		rule.Category = "自定义归类"
	}
	if rule.ServiceID == "" {
		rule.ServiceID = "custom-" + slugify(rule.Name)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	compiled := compileOverride(rule)
	replaced := false
	for i := range c.overrides {
		if strings.EqualFold(c.overrides[i].rule.Pattern, rule.Pattern) {
			c.overrides[i] = compiled
			replaced = true
			break
		}
	}
	if !replaced {
		c.overrides = append(c.overrides, compiled)
	}
	return c.saveOverridesLocked()
}

func (c *Classifier) DeleteOverride(pattern string) error {
	if c == nil {
		return errors.New("classifier unavailable")
	}
	pat := strings.ToLower(strings.TrimSpace(pattern))
	if pat == "" {
		return errors.New("pattern is required")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.overrides[:0]
	for _, co := range c.overrides {
		if !strings.EqualFold(co.rule.Pattern, pat) {
			out = append(out, co)
		}
	}
	c.overrides = out
	return c.saveOverridesLocked()
}

// Classify resolves a domain, IP, or CIDR using Custom -> GeoSite.dat -> ASN.mmdb.
func (c *Classifier) Classify(rawHost string) (ServiceInfo, bool) {
	if c == nil {
		return ServiceInfo{}, false
	}
	host := normalizeHost(rawHost)
	if host == "" || host == "(other)" {
		return ServiceInfo{}, false
	}
	c.maybeRefresh()

	ip, isIP := parseHostAddr(host)

	c.mu.RLock()
	defer c.mu.RUnlock()

	// 1. Custom user overrides (highest priority)
	for _, co := range c.overrides {
		if co.hasPfx && isIP && co.prefix.Contains(ip) {
			return ServiceInfo{
				ID:       co.rule.ServiceID,
				Name:     co.rule.Name,
				Category: co.rule.Category,
				IconHost: co.rule.IconHost,
				Source:   "custom",
			}, true
		}
		if !co.hasPfx && !isIP {
			if co.isSuff {
				if host == co.pattern || strings.HasSuffix(host, "."+co.pattern) {
					return ServiceInfo{
						ID:       co.rule.ServiceID,
						Name:     co.rule.Name,
						Category: co.rule.Category,
						IconHost: co.rule.IconHost,
						Source:   "custom",
					}, true
				}
			} else if host == co.pattern {
				return ServiceInfo{
					ID:       co.rule.ServiceID,
					Name:     co.rule.Name,
					Category: co.rule.Category,
					IconHost: co.rule.IconHost,
					Source:   "custom",
				}, true
			}
		}
	}

	// 2. Pure IP / CIDR -> ASN.mmdb
	if isIP {
		if info, ok := c.asn.lookup(ip); ok {
			return info, true
		}
		return ServiceInfo{}, false
	}

	// 3. Domain -> GeoSite.dat
	if m, ok := c.geosite.lookup(host); ok {
		return ServiceInfo{
			ID:       m.ID,
			Name:     m.Name,
			Category: m.Category,
			IconHost: m.IconHost,
			Source:   "geosite",
		}, true
	}

	return ServiceInfo{}, false
}

// ClassifyHosts resolves a batch of hosts into a deduplicated lookup map.
func (c *Classifier) ClassifyHosts(hosts []string) map[string]ServiceInfo {
	if c == nil || len(hosts) == 0 {
		return nil
	}
	out := make(map[string]ServiceInfo, len(hosts))
	for _, h := range hosts {
		key := strings.TrimSpace(h)
		if key == "" {
			continue
		}
		if _, seen := out[key]; seen {
			continue
		}
		if info, ok := c.Classify(key); ok {
			out[key] = info
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func normalizeHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	// Strip :port for domain:port or ipv4:port (skip IPv6 literals)
	if strings.Count(h, ":") == 1 {
		if idx := strings.LastIndexByte(h, ':'); idx > 0 {
			h = h[:idx]
		}
	}
	return h
}

func parseHostAddr(host string) (netip.Addr, bool) {
	if pfx, err := netip.ParsePrefix(host); err == nil {
		return pfx.Addr().Unmap(), true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap(), true
	}
	return netip.Addr{}, false
}

func slugify(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "rule"
	}
	return res
}
