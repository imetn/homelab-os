package traffic

import (
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"homelab-agent/internal/config"
)

// writeCountryDB builds the smallest valid MaxMind DB: every IPv4 address maps to iso.
func writeCountryDB(t *testing.T, path, iso string) {
	t.Helper()
	str := func(s string) string { return string([]byte{0x40 | byte(len(s))}) + s }
	num := func(kind, n byte) string { return string([]byte{kind | 1, n}) }
	const u16, u32 = 0xA0, 0xC0
	// One node, both records point at the start of the data section: node count + 16.
	db := string([]byte{0, 0, 17, 0, 0, 17}) + string(make([]byte, 16)) + str(iso) +
		"\xab\xcd\xefMaxMind.com" + "\xe6" +
		str("node_count") + num(u32, 1) +
		str("record_size") + num(u16, 24) +
		str("ip_version") + num(u16, 4) +
		str("database_type") + str("Test") +
		str("binary_format_major_version") + num(u16, 2) +
		str("binary_format_minor_version") + "\xa0"
	if err := os.WriteFile(path, []byte(db), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCountryDBPaths(t *testing.T) {
	site := config.Default()
	tc := NewCollectorWithMode(t.TempDir(), true)
	tc.Attach(func() *config.SiteConfig { return site }, nil, nil)
	packaged := []string{"/etc/nikki/run/Country.mmdb", "/etc/openclash/Country.mmdb"}
	if got := tc.countryDBPaths(); !slices.Equal(got, packaged) {
		t.Fatalf("paths = %v, want %v", got, packaged)
	}
	site.CountryDB = " /data/country.mmdb "
	if got := tc.countryDBPaths(); !slices.Equal(got, append([]string{"/data/country.mmdb"}, packaged...)) {
		t.Fatalf("paths = %v, want the configured file first", got)
	}
}

func TestRefreshCountryDB(t *testing.T) {
	dir := t.TempDir()
	tc := NewCollectorWithMode(dir, true)
	own, proxy := filepath.Join(dir, "own.mmdb"), filepath.Join(dir, "proxy.mmdb")
	paths := []string{own, filepath.Join(dir, "missing.mmdb"), proxy}
	country := func() string {
		return tc.countries.Load().lookupISO(netip.MustParseAddr("8.8.8.8"))
	}
	if last := tc.refreshCountryDB(paths, nil); last != nil || country() != "" {
		t.Fatal("without a database addresses must stay unlocated")
	}

	writeCountryDB(t, proxy, "CN")
	last := tc.refreshCountryDB(paths, nil)
	if last == nil || country() != "CN" {
		t.Fatalf("fallback database gave %q, want CN", country())
	}
	loaded := tc.countries.Load()
	if last = tc.refreshCountryDB(paths, last); tc.countries.Load() != loaded {
		t.Fatal("an unchanged database was loaded again")
	}

	if err := os.WriteFile(own, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if last = tc.refreshCountryDB(paths, last); last == nil || country() != "CN" {
		t.Fatal("a damaged file must not replace the working database")
	}

	writeCountryDB(t, own, "JP")
	if last = tc.refreshCountryDB(paths, last); country() != "JP" {
		t.Fatalf("preferred database gave %q, want JP", country())
	}
	for _, p := range []string{own, proxy} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if tc.refreshCountryDB(paths, last) == nil || country() != "JP" {
		t.Fatal("a database that disappears must keep the last good copy")
	}
}
