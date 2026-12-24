package deco

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

// State is the outcome of one poll.
type State int

const (
	Failed State = iota
	OK
	// Paused means polling holds back on purpose, which is no reason for an alert.
	Paused
)

const (
	pollBudget  = time.Minute
	unitsMaxAge = time.Minute
	// The owner has one session. After losing it, leave it to the phone app for a while.
	holdMin = 3 * time.Minute
	holdMax = 24 * time.Minute
	// A session that lasted this long was not part of a tug of war.
	calmSession = 10 * time.Minute
)

// Mesh is one reading. Stations[i] are attached to Units[i].
type Mesh struct {
	Units    []Unit
	Stations [][]Station
}

// Source polls the main unit of a Deco mesh and keeps its session between polls.
type Source struct {
	mu        sync.Mutex
	client    *Client
	host      string
	file      string
	fileStamp string
	units     []Unit
	unitsAt   time.Time
	loginAt   time.Time
	nextLogin time.Time
	hold      time.Duration
	served    bool // this session has returned data
	lost      bool // the session was taken over, as opposed to a login that failed
	refused   bool // wrong password: wait for a new file, since each try counts toward a lockout
	lastLog   string
	newClient func(host, password string) *Client // replaced in tests
}

// logOnce keeps a lasting fault from filling the log.
func (d *Source) logOnce(msg string) {
	if msg != d.lastLog {
		d.lastLog = msg
		if msg != "" {
			log.Printf("deco: %s", msg)
		}
	}
}

// readSecretFile returns the owner password. Like ssh, it refuses a file others can read.
func readSecretFile(path string) (secret, stamp string, err error) {
	if path == "" {
		return "", "", errors.New("passwordFile is not set")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", "", err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm()&0o077 != 0 {
		return "", "", errors.New("passwordFile must be a regular file with mode 600")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1024))
	if err != nil {
		return "", "", err
	}
	secret = strings.TrimRight(string(raw), "\r\n")
	if secret == "" {
		return "", "", errors.New("passwordFile is empty")
	}
	return secret, fmt.Sprint(st.ModTime().UnixNano(), "/", st.Size()), nil
}

// configure starts over when the address or the password file changed.
func (d *Source) configure(ip, passwordFile string) error {
	secret, stamp, err := readSecretFile(passwordFile)
	if err != nil {
		d.client = nil
		return err
	}
	if d.client != nil && d.host == ip && d.file == passwordFile && d.fileStamp == stamp {
		return nil
	}
	if net.ParseIP(ip) == nil {
		d.client = nil
		return errors.New("the primary AP needs an ip")
	}
	host := ip
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	newClient := d.newClient
	if newClient == nil {
		newClient = New
	}
	d.client, d.host, d.file, d.fileStamp = newClient(host, secret), ip, passwordFile, stamp
	d.units, d.nextLogin, d.hold, d.lost, d.refused = nil, time.Time{}, 0, false, false
	return nil
}

func (d *Source) holdBack(now time.Time) {
	d.hold = min(max(d.hold*2, holdMin), holdMax)
	d.nextLogin = now.Add(d.hold)
}

func (d *Source) login(ctx context.Context, now time.Time) State {
	if d.refused {
		return Failed
	}
	if now.Before(d.nextLogin) {
		if d.lost {
			return Paused
		}
		return Failed
	}
	if err := d.client.Login(ctx); err != nil {
		if errors.Is(err, ErrPassword) {
			d.refused = true
			d.logOnce("the owner password was refused, waiting for passwordFile to change")
			return Failed
		}
		d.lost = false
		d.holdBack(now)
		d.logOnce("login failed: " + err.Error())
		return Failed
	}
	d.loginAt, d.unitsAt, d.served = now, time.Time{}, false
	return OK
}

// Poll reads the mesh once. The caller decides how often. Failures go to the log,
// which never gets the password, the session or the content of an answer.
func (d *Source) Poll(parent context.Context, ip, passwordFile string, now time.Time) (Mesh, State) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.configure(ip, passwordFile); err != nil {
		d.logOnce(err.Error())
		return Mesh{}, Failed
	}
	ctx, cancel := context.WithTimeout(parent, pollBudget)
	defer cancel()
	if !d.client.LoggedIn() {
		if state := d.login(ctx, now); state != OK {
			return Mesh{}, state
		}
	}
	stations, err := d.collect(ctx, now)
	if err == nil {
		if now.Sub(d.loginAt) >= calmSession {
			d.hold = 0
		}
		d.served = true
		d.logOnce("")
		return Mesh{Units: d.units, Stations: stations}, OK
	}
	if parent.Err() != nil {
		return Mesh{}, Paused
	}
	if errors.Is(err, ErrSessionLost) {
		if now.Sub(d.loginAt) >= calmSession {
			d.hold = 0
		}
		d.holdBack(now)
		d.logOnce(fmt.Sprintf("%v, signing in again in %v", err, d.hold))
		// A session that never returned data was not taken over, the firmware is the problem.
		if d.lost = d.served; d.lost {
			return Mesh{}, Paused
		}
		return Mesh{}, Failed
	}
	d.logOnce(err.Error())
	return Mesh{}, Failed
}

// collect returns the stations of each unit, by the unit's position in d.units.
func (d *Source) collect(ctx context.Context, now time.Time) ([][]Station, error) {
	if now.Sub(d.unitsAt) >= unitsMaxAge {
		units, err := d.client.Units(ctx)
		if err != nil {
			return nil, err
		}
		hasMain := false
		for _, u := range units {
			hasMain = hasMain || u.Main
		}
		if !hasMain {
			return nil, errors.New("this unit is not the main one of the mesh, set ip to the main unit")
		}
		d.units, d.unitsAt = units, now
	}
	out := make([][]Station, len(d.units))
	for i, u := range d.units {
		if !u.Connected {
			continue
		}
		var err error
		if out[i], err = d.client.Stations(ctx, u); err != nil {
			return nil, err
		}
	}
	return out, nil
}
