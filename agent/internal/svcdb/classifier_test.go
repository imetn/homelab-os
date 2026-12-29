package svcdb

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCustomOverrideUpsertMatchDeleteAndPersist(t *testing.T) {
	dir := t.TempDir()
	c := New(dir)
	defer c.Close()

	if err := c.UpsertOverride(OverrideRule{
		Pattern:  ".example.org",
		Name:     "Example Service",
		Category: "自定义归类",
	}); err != nil {
		t.Fatalf("UpsertOverride failed: %v", err)
	}

	got, ok := c.Classify("api.example.org")
	if !ok {
		t.Fatalf("expected api.example.org to match .example.org override")
	}
	if got.Name != "Example Service" || got.Source != "custom" {
		t.Fatalf("unexpected identity: %+v", got)
	}

	// Verify persistence across classifier reload.
	c2 := New(dir)
	defer c2.Close()
	if got2, ok2 := c2.Classify("example.org"); !ok2 || got2.Name != "Example Service" {
		t.Fatalf("expected persisted override for example.org, got ok=%v %+v", ok2, got2)
	}

	if err := c2.DeleteOverride(".example.org"); err != nil {
		t.Fatalf("DeleteOverride failed: %v", err)
	}
	if _, ok3 := c2.Classify("api.example.org"); ok3 {
		t.Fatalf("expected deleted override to no longer match")
	}
}

func TestSaveSourcesValidation(t *testing.T) {
	c := New(t.TempDir())
	defer c.Close()

	if err := c.SaveSources(SourceConfig{GeoSiteURL: "ftp://invalid", ASNURL: DefaultASNURL, AutoUpdateHours: 24}); err == nil {
		t.Fatalf("expected error for non-http geositeUrl")
	}
	if err := c.SaveSources(SourceConfig{GeoSiteURL: DefaultGeoSiteURL, ASNURL: "file:///etc/passwd", AutoUpdateHours: 24}); err == nil {
		t.Fatalf("expected error for non-http asnUrl")
	}
	if err := c.SaveSources(SourceConfig{GeoSiteURL: DefaultGeoSiteURL, ASNURL: DefaultASNURL, AutoUpdateHours: -1}); err == nil {
		t.Fatalf("expected error for negative autoUpdateHours")
	}
	if err := c.SaveSources(SourceConfig{GeoSiteURL: DefaultGeoSiteURL, ASNURL: DefaultASNURL, AutoUpdateHours: 24}); err != nil {
		t.Fatalf("expected valid SourceConfig to succeed: %v", err)
	}
	if got := c.GetSources(); got.AutoUpdateHours != 24 {
		t.Fatalf("expected AutoUpdateHours=24, got %d", got.AutoUpdateHours)
	}
}

func TestGeoSiteProtobufDecodeAndMatch(t *testing.T) {
	// Build a minimal valid v2ray GeoSiteList protobuf:
	// GeoSiteList { repeated GeoSite entry = 1 }
	// GeoSite { string country_code = 1; repeated Domain domain = 2 }
	// Domain { Type type = 1 (2=Domain, 3=Full); string value = 2 }
	encodeVarint := func(v uint64) []byte {
		var out []byte
		for v >= 0x80 {
			out = append(out, byte(v)|0x80)
			v >>= 7
		}
		return append(out, byte(v))
	}
	encodeLenField := func(fieldNum uint64, payload []byte) []byte {
		var out []byte
		out = append(out, encodeVarint((fieldNum<<3)|2)...)
		out = append(out, encodeVarint(uint64(len(payload)))...)
		return append(out, payload...)
	}
	encodeDomain := func(typ uint64, val string) []byte {
		var d []byte
		d = append(d, encodeVarint((1<<3)|0)...)
		d = append(d, encodeVarint(typ)...)
		d = append(d, encodeLenField(2, []byte(val))...)
		return d
	}

	var geoSite []byte
	geoSite = append(geoSite, encodeLenField(1, []byte("GITHUB"))...)
	geoSite = append(geoSite, encodeLenField(2, encodeDomain(2, "github.com"))...)
	geoSite = append(geoSite, encodeLenField(2, encodeDomain(3, "raw.githubusercontent.com"))...)
	listBytes := encodeLenField(1, geoSite)

	p := filepath.Join(t.TempDir(), "GeoSite.dat")
	if err := os.WriteFile(p, listBytes, 0o600); err != nil {
		t.Fatalf("write geosite.dat: %v", err)
	}
	gs, err := loadGeoSiteFile(p)
	if err != nil {
		t.Fatalf("loadGeoSiteFile failed: %v", err)
	}
	if id, ok := gs.lookup("api.github.com"); !ok || id.ID != "github" {
		t.Fatalf("expected api.github.com -> github, got ok=%v %+v", ok, id)
	}
	if id, ok := gs.lookup("raw.githubusercontent.com"); !ok || id.ID != "github" {
		t.Fatalf("expected raw.githubusercontent.com -> github, got ok=%v %+v", ok, id)
	}
}

func TestASNIdentityMapping(t *testing.T) {
	id := mapASNToService(13335, "Cloudflare, Inc.")
	if id.ID != "cloudflare" || id.Source != "asn" {
		t.Fatalf("expected cloudflare ASN mapping, got %+v", id)
	}
	generic := mapASNToService(64512, "Example Telecom Ltd")
	if generic.ID != "asn-64512" || generic.Source != "asn" {
		t.Fatalf("expected generic ASN fallback, got %+v", generic)
	}
}
