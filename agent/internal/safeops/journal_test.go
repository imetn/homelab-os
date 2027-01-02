package safeops

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Store, string, *time.Duration) {
	t.Helper()
	d := t.TempDir()
	f := filepath.Join(d, "dhcp")
	if err := os.WriteFile(f, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Hour
	return &Store{Dir: filepath.Join(d, "recovery"), Config: map[string]string{"dhcp": f}, Boot: "boot-a", Elapsed: func() time.Duration { return elapsed }, Restore: func(Service) error { return nil }}, f, &elapsed
}
func TestRecoveryIsolation(t *testing.T) {
	for _, scenario := range []string{"expire", "reboot", "confirm", "drift", "retry", "busy", "wrong-id", "after-apply"} {
		t.Run(scenario, func(t *testing.T) {
			s, f, now := fixture(t)
			id, err := s.Apply(Service{Name: "dhcp"}, []byte("original"), []byte("candidate"))
			var restored []string
			s.OnRestored = func(id string) { restored = append(restored, id) }
			defer func() {
				if scenario == "confirm" || scenario == "drift" {
					if len(restored) != 0 {
						t.Error("false restore notification")
					}
					return
				}
				if len(restored) != 1 || restored[0] != id {
					t.Error("missing or duplicate restore notification")
				}
			}()
			if err != nil {
				t.Fatal(err)
			}
			if err = s.Confirm(id); !errors.Is(err, ErrStale) {
				t.Fatal("accepted unverified candidate", err)
			}
			if scenario != "after-apply" {
				if err = s.Ready(id); err != nil {
					t.Fatal(err)
				}
			}
			if info, err := os.Stat(s.path()); err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("recovery permissions")
			}
			if err = s.Recover(""); err != nil {
				t.Fatal(err)
			}
			check := func(want string) {
				t.Helper()
				data, err := os.ReadFile(f)
				if err != nil || string(data) != want {
					t.Fatalf("wanted %s, got %q: %v", want, data, err)
				}
			}
			check("candidate")
			switch scenario {
			case "confirm":
				if err = s.Confirm(id); err != nil {
					t.Fatal(err)
				}
			case "drift":
				if err = os.WriteFile(f, []byte("external"), 0600); err != nil {
					t.Fatal(err)
				}
				if !errors.Is(s.Confirm(id), ErrDrift) || !errors.Is(s.Recover(id), ErrDrift) {
					t.Fatal("overwrote external change")
				}
				check("external")
				return
			case "reboot":
				s.Boot = "boot-b"
			case "retry":
				s.Restore = func(Service) error { return errors.New("retry") }
				if s.Recover(id) == nil || !s.HasPending() {
					t.Fatal("failed reload lost journal")
				}
				check("original")
				*now += 30 * time.Second
				s.Restore = func(Service) error { return nil }
			case "busy":
				if _, err = s.Apply(Service{Name: "dhcp"}, nil, []byte("x")); !errors.Is(err, ErrBusy) {
					t.Fatal(err)
				}
			case "wrong-id":
				if !errors.Is(s.Recover("old"), ErrStale) {
					t.Fatal("stale undo")
				}
			}
			if scenario != "reboot" && scenario != "retry" {
				*now += Window
			}
			if s.Confirm(id) == nil {
				t.Fatal("late confirmation")
			}
			if err = s.Recover(""); err != nil || s.HasPending() {
				t.Fatal("recovery", err)
			}
			if scenario == "confirm" {
				check("candidate")
			} else {
				check("original")
			}
		})
	}
}
func TestConcurrency(t *testing.T) {
	s, _, _ := fixture(t)
	var success atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Apply(Service{Name: "dhcp"}, []byte("original"), bytes.Repeat([]byte("x"), 100)); err == nil {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatal(success.Load())
	}
}

func TestPersistentRecoveryLimit(t *testing.T) {
	s, path, now := fixture(t)
	id, err := s.Apply(Service{Name: "dhcp"}, []byte("original"), []byte("new"))
	if err != nil {
		t.Fatal(err)
	}
	attempts := 0
	s.Restore = func(Service) error { attempts++; return errors.New("fixture restart failure") }
	if s.Recover(id) == nil {
		t.Fatal("unexpected success")
	}
	// Start each poll with a fresh Store. No in-memory counter can pass this test.
	for sec := 1; sec <= 600; sec++ {
		*now += time.Second
		other := *s
		err = other.Recover("")
		want := 1
		if sec >= 30 {
			want++
		}
		if sec >= 150 {
			want++
		}
		if attempts != want || err == nil {
			t.Fatalf("after %ds: attempts=%d, err=%v", sec, attempts, err)
		}
	}
	p, err := s.Pending()
	if err != nil || !p.Manual || p.Ready || !p.Restoring {
		t.Fatal(p, err)
	}
	s.Boot = "other"
	if !errors.Is(s.Recover(""), ErrManual) || attempts != 3 {
		t.Fatal("unbounded on reboot")
	}
	if b, _ := os.ReadFile(path); string(b) != "original" {
		t.Fatal("lost original")
	}
}

func TestApplyCleansPendingWhenLiveFileUnchanged(t *testing.T) {
	t.Run("drift_before_replace", func(t *testing.T) {
		s, f, now := fixture(t)
		once := false
		s.Elapsed = func() time.Duration {
			if !once {
				once = true
				if err := os.WriteFile(f, []byte("external"), 0o600); err != nil {
					t.Errorf("inject external write: %v", err)
				}
			}
			return *now
		}
		id, err := s.Apply(Service{Name: "dhcp"}, []byte("original"), []byte("candidate"))
		if !errors.Is(err, ErrDrift) || id != "" {
			t.Fatalf("Apply() = (%q, %v), want (\"\", ErrDrift)", id, err)
		}
		if s.HasPending() {
			t.Fatal("expected pending journal to be cleared on pre-replace drift")
		}
		if got, rerr := os.ReadFile(f); rerr != nil || string(got) != "external" {
			t.Fatalf("live file = (%q, %v), want \"external\"", got, rerr)
		}
		if _, err := s.Apply(Service{Name: "dhcp"}, []byte("external"), []byte("next")); err != nil {
			t.Fatalf("follow-up Apply failed: %v", err)
		}
	})

	t.Run("replace_error_before_rename", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores read-only directory mode")
		}
		s, f, _ := fixture(t)
		cfgDir := filepath.Dir(f)
		// Keep recovery journal in a separate writable directory so only live Replace fails.
		s.Dir = t.TempDir()
		if err := os.Chmod(cfgDir, 0o500); err != nil {
			t.Fatal(err)
		}
		restored := false
		defer func() {
			if !restored {
				_ = os.Chmod(cfgDir, 0o700)
			}
		}()
		id, err := s.Apply(Service{Name: "dhcp"}, []byte("original"), []byte("candidate"))
		if err == nil || id != "" {
			t.Fatalf("Apply() = (%q, %v), want (\"\", error)", id, err)
		}
		if s.HasPending() {
			t.Fatal("expected pending journal to be cleared when Replace failed before rename")
		}
		if got, rerr := os.ReadFile(f); rerr != nil || string(got) != "original" {
			t.Fatalf("live file = (%q, %v), want \"original\"", got, rerr)
		}
		if err := os.Chmod(cfgDir, 0o700); err != nil {
			t.Fatal(err)
		}
		restored = true
		if _, err := s.Apply(Service{Name: "dhcp"}, []byte("original"), []byte("next")); err != nil {
			t.Fatalf("follow-up Apply failed: %v", err)
		}
	})
}
