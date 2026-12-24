// Package deco reads a TP-Link Deco mesh through the web API of its main unit.
// It only sends the login and two read requests, and changes nothing on the device.
//
// The protocol is not documented by TP-Link. It was learned from
// github.com/amosyuen/ha-tplink-deco (MIT) and
// github.com/AlexandrErohin/TP-Link-Archer-C6U (GPL-3.0); no code was taken from them.
package deco

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrSessionLost means the unit no longer accepts the session. The usual cause is
	// the owner signing in somewhere else: only one owner session exists at a time.
	ErrSessionLost = errors.New("session no longer accepted")
	// ErrPassword means the unit refused the owner password. Trying again locks the login.
	ErrPassword = errors.New("owner password refused")
)

const (
	// The main unit asks the others, and can take many seconds while the mesh is busy.
	requestTimeout = 30 * time.Second
	dialTimeout    = 5 * time.Second
	maxReplyBytes  = 2 << 20
)

// Client holds one owner session. It is not safe for concurrent use.
type Client struct {
	base, password string
	http           *http.Client

	key    sessionKey
	sign   publicKey
	seq    int
	stok   string
	cookie string
}

// New prepares a client for the main unit at host. It does not connect yet.
func New(host, password string) *Client {
	return &Client{
		base:     "http://" + host + "/cgi-bin/luci/",
		password: password,
		http: &http.Client{
			// A LAN device: never go through a proxy from the environment, and never
			// carry the session to wherever a redirect points.
			Transport: &http.Transport{
				DialContext:     (&net.Dialer{Timeout: dialTimeout}).DialContext,
				MaxIdleConns:    1,
				IdleConnTimeout: 90 * time.Second,
			},
			Timeout:       requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// LoggedIn reports whether a session is held. The unit may have dropped it since.
func (c *Client) LoggedIn() bool { return c.stok != "" }

func (c *Client) drop() { c.stok, c.cookie = "", "" }

// Login opens a new owner session, which signs the owner out everywhere else.
func (c *Client) Login(ctx context.Context) error {
	c.drop()
	var keys struct {
		Password []string `json:"password"`
	}
	if err := c.fetchPublic(ctx, "keys", &keys); err != nil {
		return err
	}
	pwKey, err := parsePublicKey(keys.Password)
	if err != nil {
		return fmt.Errorf("password key: %w", err)
	}
	var auth struct {
		Key []string `json:"key"`
		Seq int      `json:"seq"`
	}
	if err = c.fetchPublic(ctx, "auth", &auth); err != nil {
		return err
	}
	if c.sign, err = parsePublicKey(auth.Key); err != nil {
		return fmt.Errorf("signing key: %w", err)
	}
	c.seq = auth.Seq
	if c.key, err = newSessionKey(); err != nil {
		return err
	}
	sealedPassword, err := pwKey.encrypt(c.password)
	if err != nil {
		return err
	}
	reply, header, err := c.exchange(ctx, ";stok=/login?form=login", map[string]any{
		"operation": "login", "params": map[string]any{"password": sealedPassword},
	})
	if err != nil {
		return err
	}
	if reply.Code == "-5002" {
		return ErrPassword
	}
	var result struct {
		Stok string `json:"stok"`
	}
	if reply.Code != "0" || json.Unmarshal(reply.Result, &result) != nil || result.Stok == "" {
		return fmt.Errorf("login: error code %s", reply.Code)
	}
	for _, ck := range (&http.Response{Header: header}).Cookies() {
		if ck.Name == "sysauth" {
			c.cookie = ck.Value
		}
	}
	if c.cookie == "" {
		return errors.New("login: no session cookie")
	}
	c.stok = result.Stok
	return nil
}

// Units lists the units of the mesh. Only the main unit knows all of them.
func (c *Client) Units(ctx context.Context) ([]Unit, error) {
	var out struct {
		List []record `json:"device_list"`
	}
	if err := c.read(ctx, "admin/device?form=device_list", nil, &out); err != nil {
		return nil, fmt.Errorf("device list: %w", err)
	}
	units := make([]Unit, 0, len(out.List))
	for _, r := range out.List {
		units = append(units, r.unit())
	}
	return units, nil
}

// Stations lists the devices attached to one unit, named by the MAC from Units.
func (c *Client) Stations(ctx context.Context, unit Unit) ([]Station, error) {
	var out struct {
		List []record `json:"client_list"`
	}
	if err := c.read(ctx, "admin/client?form=client_list", map[string]any{"device_mac": unit.rawMAC}, &out); err != nil {
		return nil, fmt.Errorf("client list: %w", err)
	}
	stations := make([]Station, 0, len(out.List))
	for _, r := range out.List {
		stations = append(stations, r.station())
	}
	return stations, nil
}

type reply struct {
	Code   string
	Result json.RawMessage
}

func (c *Client) read(ctx context.Context, path string, params map[string]any, out any) error {
	if !c.LoggedIn() {
		return ErrSessionLost
	}
	body := map[string]any{"operation": "read"}
	if params != nil {
		body["params"] = params
	}
	reply, _, err := c.exchange(ctx, ";stok="+c.stok+"/"+path, body)
	if err == nil && reply.Code != "0" {
		err = fmt.Errorf("%w (error code %s)", ErrSessionLost, reply.Code)
	}
	if err == nil && json.Unmarshal(reply.Result, out) != nil {
		err = errBadReply
	}
	// Firmware answers a dead session in several ways: 403, an empty body, an error
	// code. So any answer that isn't data ends the session, and a network error doesn't.
	if err != nil && !isNetworkError(err) {
		c.drop()
		if !errors.Is(err, ErrSessionLost) {
			err = fmt.Errorf("%w: %w", ErrSessionLost, err)
		}
	}
	return err
}

// fetchPublic reads a login parameter, which is neither encrypted nor signed.
func (c *Client) fetchPublic(ctx context.Context, form string, out any) error {
	raw, _, err := c.post(ctx, ";stok=/login?form="+form+"&operation=read", "")
	if err != nil {
		return fmt.Errorf("login %s: %w", form, err)
	}
	var env struct {
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(raw, &env) != nil || json.Unmarshal(env.Result, out) != nil {
		return fmt.Errorf("login %s: %w", form, errBadReply)
	}
	return nil
}

func (c *Client) exchange(ctx context.Context, path string, body map[string]any) (reply, http.Header, error) {
	plain, err := json.Marshal(body)
	if err != nil {
		return reply{}, nil, err
	}
	data, err := c.key.seal(plain)
	if err != nil {
		return reply{}, nil, err
	}
	text := "h=" + credentialHash(c.password) + "&s=" + strconv.Itoa(c.seq+len(data))
	if !c.LoggedIn() {
		text = "k=" + c.key.key + "&i=" + c.key.iv + "&" + text
	}
	sign, err := c.sign.encrypt(text)
	if err != nil {
		return reply{}, nil, err
	}
	raw, header, err := c.post(ctx, path, "sign="+sign+"&data="+url.QueryEscape(data))
	if err != nil {
		return reply{}, nil, err
	}
	var sealed struct {
		Data string `json:"data"`
	}
	if json.Unmarshal(raw, &sealed) != nil {
		return reply{}, nil, errBadReply
	}
	opened, err := c.key.open(sealed.Data)
	if err != nil {
		return reply{}, nil, err
	}
	var env struct {
		Code   json.RawMessage `json:"error_code"`
		Result json.RawMessage `json:"result"`
	}
	// Names can hold bytes that aren't UTF-8. encoding/json replaces those.
	if json.Unmarshal(opened, &env) != nil {
		return reply{}, nil, errBadReply
	}
	code := strings.Trim(string(env.Code), `"`)
	if code == "" {
		code = "missing"
	}
	return reply{Code: code, Result: env.Result}, header, nil
}

// statusError is an answer with an HTTP error status.
type statusError int

func (e statusError) Error() string {
	if e >= 300 && e < 400 {
		return fmt.Sprintf("HTTP %d, redirects such as to HTTPS are not followed", int(e))
	}
	return fmt.Sprintf("HTTP %d", int(e))
}

type networkError struct{ err error }

func (e networkError) Error() string { return e.err.Error() }
func (e networkError) Unwrap() error { return e.err }

func isNetworkError(err error) bool {
	var ne networkError
	return errors.As(err, &ne)
}

func (c *Client) post(ctx context.Context, path, body string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader([]byte(body)))
	if err != nil {
		return nil, nil, errors.New("bad address")
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.cookie != "" {
		req.AddCookie(&http.Cookie{Name: "sysauth", Value: c.cookie})
	}
	res, err := c.http.Do(req)
	if err != nil {
		// url.Error prints the address, and the address holds the session token.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, nil, networkError{err}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxReplyBytes))
	if err != nil {
		return nil, nil, networkError{err}
	}
	if res.StatusCode != http.StatusOK {
		return nil, nil, statusError(res.StatusCode)
	}
	return raw, res.Header, nil
}
