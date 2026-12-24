package deco

import (
	"bytes"
	"context"
	"errors"
	"log"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClientReadsMesh(t *testing.T) {
	_, srv := newFakeDeco(t)
	c := testClient(srv, testPassword)
	ctx := context.Background()
	if _, err := c.Units(ctx); !errors.Is(err, ErrSessionLost) {
		t.Fatalf("reading without a login = %v", err)
	}
	if err := c.Login(ctx); err != nil {
		t.Fatal(err)
	}
	units, err := c.Units(ctx)
	if err != nil || len(units) != 2 {
		t.Fatalf("units = %+v, %v", units, err)
	}
	sat, main := units[0], units[1]
	if sat.MAC != "02:00:00:00:01:02" || sat.IP != "192.0.2.12" || sat.Main || !sat.Connected ||
		len(sat.Backhaul) != 1 || sat.Backhaul[0] != "wired" || sat.BackhaulMbps != 1000 || sat.ParentMAC != main.MAC {
		t.Fatalf("satellite = %+v", sat)
	}
	if !main.Main || main.ParentMAC != "" || main.Backhaul != nil || main.BackhaulMbps != 0 {
		t.Fatalf("main unit = %+v", main)
	}
	got, err := c.Stations(ctx, main)
	want := Station{MAC: "02:00:00:00:02:01", IP: "192.0.2.21", Name: "Büro-Tablet", Online: true, Band: "5g", DownMbps: 12.5, UpMbps: 0.25}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("stations of the main unit = %+v, %v", got, err)
	}
	got, err = c.Stations(ctx, sat)
	want = Station{MAC: "02:00:00:00:02:02", IP: "192.0.2.22", Name: "plain name", Online: true, Band: "wired", UpMbps: 0.008}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("stations of the satellite = %+v, %v", got, err)
	}
}

func TestClientLoginFailures(t *testing.T) {
	_, srv := newFakeDeco(t)
	if err := testClient(srv, "wrong").Login(context.Background()); !errors.Is(err, ErrPassword) {
		t.Fatalf("wrong password = %v", err)
	}
	redirect := httptest.NewServer(http.RedirectHandler("https://192.0.2.99/", http.StatusTemporaryRedirect))
	defer redirect.Close()
	if err := testClient(redirect, testPassword).Login(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("redirect = %v", err)
	}
	junk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
	defer junk.Close()
	if err := testClient(junk, testPassword).Login(context.Background()); !errors.Is(err, errBadReply) {
		t.Fatalf("junk = %v", err)
	}
}

func TestDeadSessionAnswers(t *testing.T) {
	f, srv := newFakeDeco(t)
	ctx := context.Background()
	sealed := func(plain string) func(http.ResponseWriter, string) bool {
		return func(w http.ResponseWriter, _ string) bool {
			data, _ := f.key.seal([]byte(plain))
			_, _ = w.Write([]byte(`{"data":"` + data + `"}`))
			return true
		}
	}
	for name, answer := range map[string]func(http.ResponseWriter, string) bool{
		"forbidden":  func(w http.ResponseWriter, _ string) bool { w.WriteHeader(403); return true },
		"empty data": func(w http.ResponseWriter, _ string) bool { _, _ = w.Write([]byte(`{"data":""}`)); return true },
		"plain error": func(w http.ResponseWriter, _ string) bool {
			_, _ = w.Write([]byte(`{"errorcode":"timeout"}`))
			return true
		},
		"error code":      sealed(`{"error_code":-5002}`),
		"no error code":   sealed(`{"result":{}}`),
		"wrong structure": sealed(`{"error_code":0,"result":{"device_list":"x"}}`),
	} {
		f.answer = nil
		c := testClient(srv, testPassword)
		if err := c.Login(ctx); err != nil {
			t.Fatal(err)
		}
		f.answer = answer
		if _, err := c.Units(ctx); !errors.Is(err, ErrSessionLost) || c.LoggedIn() {
			t.Errorf("%s: err = %v, still logged in = %v", name, err, c.LoggedIn())
		}
	}
}

func TestNetworkErrorKeepsSessionAndHidesToken(t *testing.T) {
	f, srv := newFakeDeco(t)
	c := testClient(srv, testPassword)
	if err := c.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	_, err := c.Units(context.Background())
	if err == nil || errors.Is(err, ErrSessionLost) || !c.LoggedIn() {
		t.Fatalf("err = %v, still logged in = %v", err, c.LoggedIn())
	}
	if strings.Contains(err.Error(), f.stok) {
		t.Fatalf("the error shows the session token: %v", err)
	}
}

func TestRecordTolerance(t *testing.T) {
	for _, tc := range []struct{ wire, connection, network, want string }{
		{"wireless", "band5", "main", "5g"}, {"wireless", "band5_2", "guest", "5g"}, {"wireless", "band2_4", "main", "2.4g"},
		{"wireless", "band2_4", "iot", "iot"}, {"wired", "", "", "wired"}, {"", "wired", "", "wired"}, {"wireless", "band6", "main", ""},
	} {
		if got := stationBand(tc.wire, tc.connection, tc.network); got != tc.want {
			t.Errorf("band of %+v = %q", tc, got)
		}
	}
	odd := record{"mac": 5.0, "up_speed": "inf", "down_speed": -3.0, "online": "yes", "name": "a\nb"}
	if st := odd.station(); st.MAC != "" || st.UpMbps != 0 || st.DownMbps != 0 || st.Online || st.Name != "ab" || math.IsInf(st.UpMbps, 0) {
		t.Fatalf("odd record = %+v", st)
	}
	if u := (record{"connection_type": "band5", "backhual_speed": 866.0}).unit(); len(u.Backhaul) != 1 || u.BackhaulMbps != 866 {
		t.Fatalf("unit = %+v", u)
	}
	if got := decodeName("iPad"); got != "iPad" {
		t.Fatalf("a plain name that looks like base64 = %q", got)
	}
}

// testSource polls the fake server and records what reaches the log.
func testSource(t *testing.T, srv *httptest.Server, password string) (*Source, func(time.Time) (Mesh, State), string, *bytes.Buffer) {
	t.Helper()
	var logged bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(prev) })
	file := filepath.Join(t.TempDir(), "deco.key")
	if err := os.WriteFile(file, []byte(password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Source{newClient: func(_, password string) *Client { return testClient(srv, password) }}
	return s, func(now time.Time) (Mesh, State) { return s.Poll(context.Background(), "192.0.2.11", file, now) }, file, &logged
}

func TestSourceReusesSession(t *testing.T) {
	f, srv := newFakeDeco(t)
	_, poll, _, logged := testSource(t, srv, testPassword)
	now := time.Unix(1_800_000_000, 0)
	for i := range 6 {
		mesh, state := poll(now.Add(time.Duration(i) * 10 * time.Second))
		if state != OK || len(mesh.Units) != 2 || len(mesh.Stations[0]) != 1 || len(mesh.Stations[1]) != 1 {
			t.Fatalf("poll %d = %+v, %v", i, mesh, state)
		}
	}
	lists := strings.Count(strings.Join(f.calls, " "), "device_list")
	if f.logins != 1 || lists != 1 {
		t.Fatalf("%d logins and %d unit lists in one minute", f.logins, lists)
	}
	if _, state := poll(now.Add(time.Minute)); state != OK || strings.Count(strings.Join(f.calls, " "), "device_list") != 2 {
		t.Fatal("the unit list is not refreshed")
	}
	if logged.Len() != 0 {
		t.Fatalf("log: %s", logged)
	}
}

func TestSourceLeavesSessionToOwner(t *testing.T) {
	f, srv := newFakeDeco(t)
	_, poll, _, logged := testSource(t, srv, testPassword)
	now := time.Unix(1_800_000_000, 0)
	step := func(after time.Duration, want State, logins int) {
		t.Helper()
		now = now.Add(after)
		if _, state := poll(now); state != want || f.logins != logins {
			t.Fatalf("state %v with %d logins, want %v with %d", state, f.logins, want, logins)
		}
	}
	step(0, OK, 1)
	f.takeOver()
	step(10*time.Second, Paused, 1)
	step(2*time.Minute, Paused, 1)
	step(time.Minute+time.Second, OK, 2)
	// Losing it again soon means the owner is still busy, so the pause doubles.
	f.takeOver()
	step(10*time.Second, Paused, 2)
	step(5*time.Minute, Paused, 2)
	step(time.Minute+time.Second, OK, 3)
	step(11*time.Minute, OK, 3)
	f.takeOver()
	step(10*time.Second, Paused, 3)
	step(3*time.Minute+time.Second, OK, 4)
	for _, secret := range []string{testPassword, "token", "c00c1e", credentialHash(testPassword)} {
		if strings.Contains(logged.String(), secret) {
			t.Fatalf("log contains %q: %s", secret, logged)
		}
	}
}

func TestSourceNeverRetriesRefusedPassword(t *testing.T) {
	f, srv := newFakeDeco(t)
	_, poll, file, logged := testSource(t, srv, "wrong")
	now := time.Unix(1_800_000_000, 0)
	for i := range 5 {
		if _, state := poll(now.Add(time.Duration(i) * time.Hour)); state != Failed {
			t.Fatalf("state = %v", state)
		}
	}
	if f.logins != 1 || strings.Count(logged.String(), "refused") != 1 {
		t.Fatalf("%d logins, log: %s", f.logins, logged)
	}
	if err := os.WriteFile(file, []byte(testPassword), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, state := poll(now.Add(5 * time.Hour)); state != OK {
		t.Fatalf("after fixing the file: %v", state)
	}
}

func TestSourceConfigurationErrors(t *testing.T) {
	f, srv := newFakeDeco(t)
	s, poll, file, _ := testSource(t, srv, testPassword)
	now := time.Unix(1_800_000_000, 0)
	fails := func(what, ip, path string) {
		t.Helper()
		if _, state := s.Poll(context.Background(), ip, path, now); state != Failed || len(f.calls) != 0 {
			t.Errorf("%s: state %v after %d requests", what, state, len(f.calls))
		}
	}
	fails("no file name", "192.0.2.11", "")
	fails("missing file", "192.0.2.11", file+".missing")
	fails("no address", "", file)
	fails("directory", "192.0.2.11", filepath.Dir(file))
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	fails("readable by others", "192.0.2.11", file)
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	// A satellite lists only itself, so polling it would silently miss most devices.
	f.units = `[{"mac":"` + satMAC + `","role":"slave","group_status":"connected"}]`
	if _, state := poll(now); state != Failed {
		t.Fatalf("satellite as the address: %v", state)
	}
}

func TestSourceReportsUnsupportedFirmware(t *testing.T) {
	f, srv := newFakeDeco(t)
	_, poll, _, _ := testSource(t, srv, testPassword)
	f.answer = func(w http.ResponseWriter, _ string) bool { w.WriteHeader(404); return true }
	now := time.Unix(1_800_000_000, 0)
	if _, state := poll(now); state != Failed {
		t.Fatalf("first answer unusable: %v, want an alert and not a pause", state)
	}
	if _, state := poll(now.Add(time.Minute)); state != Failed || f.logins != 1 {
		t.Fatalf("state %v, %d logins", state, f.logins)
	}
}

func TestSourceSkipsDisconnectedUnits(t *testing.T) {
	f, srv := newFakeDeco(t)
	_, poll, _, _ := testSource(t, srv, testPassword)
	f.units = strings.Replace(f.units, `"connected","connection_type"`, `"disconnected","connection_type"`, 1)
	mesh, state := poll(time.Unix(1_800_000_000, 0))
	if state != OK || mesh.Units[0].Connected || len(mesh.Stations[0]) != 0 || len(mesh.Stations[1]) != 1 {
		t.Fatalf("mesh = %+v, %v", mesh, state)
	}
}
