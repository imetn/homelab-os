package deco

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	testPassword = "correct horse battery staple"
	mainMAC      = "02-00-00-00-01-01"
	satMAC       = "02-00-00-00-01-02"
)

// fakeDeco plays the main unit: it decrypts and checks every request the way the
// firmware does, and allows one session at a time.
type fakeDeco struct {
	t        *testing.T
	mu       sync.Mutex
	pw, sig  *fakeKey
	password string
	seq      int
	key      sessionKey
	stok     string
	units    string
	stations map[string]string
	logins   int
	calls    []string
	answer   func(w http.ResponseWriter, form string) bool // takes over an authenticated answer
}

type fakeKey struct{ n, d *big.Int }

func newFakeKey(t *testing.T, bits int) *fakeKey {
	t.Helper()
	e, one := big.NewInt(65537), big.NewInt(1)
	for {
		p, errP := rand.Prime(rand.Reader, bits/2)
		q, errQ := rand.Prime(rand.Reader, bits/2)
		if errP != nil || errQ != nil {
			t.Fatal(errP, errQ)
		}
		n := new(big.Int).Mul(p, q)
		phi := new(big.Int).Mul(p.Sub(p, one), q.Sub(q, one))
		if d := new(big.Int).ModInverse(e, phi); d != nil && n.BitLen() == bits {
			return &fakeKey{n, d}
		}
	}
}

func (k *fakeKey) public() []string { return []string{k.n.Text(16), "010001"} }

func (k *fakeKey) decrypt(t *testing.T, cipherHex string) string {
	raw, err := hex.DecodeString(cipherHex)
	size := k.n.BitLen() / 8
	if err != nil || len(raw) == 0 || len(raw)%size != 0 {
		t.Errorf("bad RSA input: %d bytes, %v", len(raw), err)
		return ""
	}
	var out strings.Builder
	for ; len(raw) > 0; raw = raw[size:] {
		m := new(big.Int).Exp(new(big.Int).SetBytes(raw[:size]), k.d, k.n).FillBytes(make([]byte, size))
		end := strings.IndexByte(string(m[2:]), 0)
		if m[0] != 0 || m[1] != 2 || end < 8 {
			t.Errorf("bad PKCS #1 padding % x", m[:12])
			return ""
		}
		out.Write(m[2+end+1:])
	}
	return out.String()
}

func newFakeDeco(t *testing.T) (*fakeDeco, *httptest.Server) {
	t.Helper()
	f := &fakeDeco{
		t: t, pw: newFakeKey(t, 1024), sig: newFakeKey(t, 512), password: testPassword, seq: 700000001,
		units: `[
			{"mac":"` + satMAC + `","device_ip":"192.0.2.12","role":"slave","group_status":"connected","connection_type":["wired"],
			 "backhual_speed":"1000","previous":"` + mainMAC + `","signal_level":{"band5":"3","band2_4":"3"}},
			{"mac":"` + mainMAC + `","device_ip":"192.0.2.11","role":"master","group_status":"connected","previous":""}]`,
		stations: map[string]string{
			mainMAC: `[{"name":"` + base64.StdEncoding.EncodeToString([]byte("Büro-Tablet")) + `","mac":"02-00-00-00-02-01","ip":"192.0.2.21","online":true,
				"connection_type":"band5","wire_type":"wireless","interface":"main","up_speed":250,"down_speed":12500}]`,
			satMAC: `[{"name":"plain name","mac":"02-00-00-00-02-02","ip":"192.0.2.22","online":true,
				"connection_type":"wired","wire_type":"wired","interface":"main","up_speed":"8","down_speed":null}]`,
		},
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func testClient(srv *httptest.Server, password string) *Client {
	return New(strings.TrimPrefix(srv.URL, "http://"), password)
}

// takeOver is what the owner's phone does: a new login ends the old session.
func (f *fakeDeco) takeOver() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stok = "someone-else"
}

func (f *fakeDeco) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	form := r.URL.Query().Get("form")
	f.calls = append(f.calls, form)
	stok, path, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/cgi-bin/luci/;stok="), "/")
	if !ok || r.Method != http.MethodPost {
		f.t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		return
	}
	body, _ := io.ReadAll(r.Body)
	if path == "login" && form != "login" {
		if r.URL.Query().Get("operation") != "read" {
			f.t.Errorf("%s without operation=read", form)
		}
		result := map[string]any{"password": f.pw.public()}
		if form == "auth" {
			result = map[string]any{"key": f.sig.public(), "seq": f.seq}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"error_code": 0, "result": result})
		return
	}
	login := path == "login"
	if cookie, err := r.Cookie("sysauth"); !login && (stok != f.stok || err != nil || cookie.Value != "c00c1e") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !login && f.answer != nil && f.answer(w, form) {
		return
	}
	req := f.open(string(body), login)
	reply := map[string]any{"error_code": 0}
	switch params, _ := req["params"].(map[string]any); form {
	case "login":
		f.logins++
		if f.pw.decrypt(f.t, params["password"].(string)) != f.password {
			reply = map[string]any{"error_code": -5002, "result": map[string]any{"attemptsAllowed": 9}}
			break
		}
		f.stok = "token" + strconv.Itoa(f.logins)
		w.Header().Add("Set-Cookie", "sysauth=c00c1e;path=/cgi-bin/luci/;HttpOnly")
		reply["result"] = map[string]any{"stok": f.stok}
	case "device_list":
		reply["result"] = map[string]any{"device_list": json.RawMessage(f.units)}
	case "client_list":
		list, known := f.stations[params["device_mac"].(string)]
		if !known {
			f.t.Errorf("client_list for unknown unit %v", params["device_mac"])
			list = "[]"
		}
		reply["result"] = map[string]any{"client_list": json.RawMessage(list)}
	default:
		f.t.Errorf("unexpected form %q", form)
	}
	plain, err := json.Marshal(reply)
	if err != nil {
		f.t.Error(err)
	}
	sealed, _ := f.key.seal(plain)
	_ = json.NewEncoder(w).Encode(map[string]string{"data": sealed})
}

// open checks the signature of a request and returns what it asks for.
func (f *fakeDeco) open(body string, login bool) map[string]any {
	form, err := url.ParseQuery(body)
	if err != nil {
		f.t.Error(err)
	}
	sign, err := url.ParseQuery(f.sig.decrypt(f.t, form.Get("sign")))
	if err != nil {
		f.t.Error(err)
	}
	if login {
		f.key = sessionKey{sign.Get("k"), sign.Get("i")}
	}
	if want := strconv.Itoa(f.seq + len(form.Get("data"))); sign.Get("s") != want {
		f.t.Errorf("signature s = %s, want %s", sign.Get("s"), want)
	}
	if sign.Get("h") != credentialHash(f.password) && !login {
		f.t.Errorf("wrong credential hash")
	}
	plain, err := f.key.open(form.Get("data"))
	if err != nil {
		f.t.Errorf("request does not decrypt: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(plain, &out); err != nil {
		f.t.Error(err)
	}
	if !login && out["operation"] != "read" {
		f.t.Errorf("operation %v is not a read", out["operation"])
	}
	return out
}
