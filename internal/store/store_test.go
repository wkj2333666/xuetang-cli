package store

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func testStore(t *testing.T) *Store {
	root := t.TempDir()
	return NewStoreWithDirs(filepath.Join(root, "config"), filepath.Join(root, "state"), filepath.Join(root, "cache"))
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestDirectories(t *testing.T) {
	root := t.TempDir()
	for _, kind := range []string{"CONFIG", "STATE", "CACHE"} {
		t.Setenv("XT_CLI_"+kind+"_DIR", "")
		t.Setenv("XDG_"+kind+"_HOME", filepath.Join(root, kind))
	}
	s, err := NewStore()
	check(t, err)
	for kind, dir := range map[string]string{"CONFIG": s.ConfigDir, "STATE": s.StateDir, "CACHE": s.CacheDir} {
		if dir != filepath.Join(root, kind, "xt-cli") {
			t.Fatal(dir)
		}
		t.Setenv("XT_CLI_"+kind+"_DIR", filepath.Join(root, kind, "override"))
	}
	s, err = NewStore()
	check(t, err)
	for kind, dir := range map[string]string{"CONFIG": s.ConfigDir, "STATE": s.StateDir, "CACHE": s.CacheDir} {
		if dir != filepath.Join(root, kind, "override") {
			t.Fatal(dir)
		}
	}
	if runtime.GOOS == "linux" {
		t.Setenv("HOME", root)
		for _, kind := range []string{"CONFIG", "STATE", "CACHE"} {
			t.Setenv("XT_CLI_"+kind+"_DIR", "")
			t.Setenv("XDG_"+kind+"_HOME", "")
		}
		s, err = NewStore()
		check(t, err)
		if s.StateDir != filepath.Join(root, ".local", "state", "xt-cli") || s.ConfigDir != filepath.Join(root, ".config", "xt-cli") || s.CacheDir != filepath.Join(root, ".cache", "xt-cli") {
			t.Fatal(s)
		}
	}
}

func TestPrivateAtomicState(t *testing.T) {
	s := testStore(t)
	check(t, s.SaveProfileConfig("", model.ProfileConfig{Username: "2025000001"}))
	check(t, s.SaveSession("", model.SessionState{CSRFToken: "token"}))
	check(t, s.SavePendingDoubleAuth("", model.PendingDoubleAuth{Username: "2025000001"}))
	check(t, s.SaveFingerprints("", model.FingerprintState{FingerPrint: "00112233445566778899aabbccddeeff"}))
	for name, root := range map[string]string{"config.json": s.ConfigDir, "session.json": s.StateDir, "pending_2fa.json": s.StateDir, "fingerprints.json": s.StateDir} {
		dir := filepath.Join(root, "profiles", "default")
		for path, want := range map[string]os.FileMode{root: 0700, filepath.Dir(dir): 0700, dir: 0700, filepath.Join(dir, name): 0600} {
			st, err := os.Stat(path)
			check(t, err)
			if runtime.GOOS != "windows" && st.Mode().Perm() != want {
				t.Errorf("%s: %o", path, st.Mode().Perm())
			}
		}
	}
	path := filepath.Join(s.StateDir, "profiles", "default", "session.json")
	before, err := os.Stat(path)
	check(t, err)
	check(t, s.SaveSession("default", model.SessionState{CSRFToken: "changed"}))
	after, err := os.Stat(path)
	check(t, err)
	if runtime.GOOS != "windows" && os.SameFile(before, after) {
		t.Fatal("session overwritten in place")
	}
	other, err := s.LoadSession("second-profile")
	check(t, err)
	if other.CSRFToken != "" {
		t.Fatal("profile leak")
	}
	current, err := s.LoadSession("")
	check(t, err)
	if current.CSRFToken != "changed" {
		t.Fatal(current)
	}
	for _, clear := range []func(string) error{s.ClearFingerprints, s.ClearSession, s.ClearPendingDoubleAuth} {
		check(t, clear(""))
		check(t, clear(""))
	}
	files, err := os.ReadDir(filepath.Dir(path))
	check(t, err)
	if len(files) != 0 {
		t.Fatal(files)
	}
}

func TestConcurrentFingerprintInit(t *testing.T) {
	s := testStore(t)
	var wg sync.WaitGroup
	results := make(chan string, 12)
	for i := range cap(results) {
		wg.Go(func() {
			fp, err := s.InitFingerprints("", model.FingerprintState{FingerPrint: string(rune('a' + i))})
			if err != nil {
				t.Error(err)
			}
			results <- fp.FingerPrint
		})
	}
	wg.Wait()
	close(results)
	fp, err := s.LoadFingerprints("")
	check(t, err)
	for value := range results {
		if value != fp.FingerPrint {
			t.Fatalf("different fingerprints %s %s", fp.FingerPrint, value)
		}
	}
}

func TestCache(t *testing.T) {
	s := testStore(t)
	for _, p := range []string{"", "other"} {
		check(t, s.CacheSet(p, "courses", 42, time.Hour))
	}
	var got int
	hit, err := s.CacheGet("", "courses", &got)
	check(t, err)
	if !hit || got != 42 {
		t.Fatal(hit, got)
	}
	check(t, s.CacheSet("", "expired", 7, time.Nanosecond))
	time.Sleep(time.Millisecond)
	hit, err = s.CacheGet("", "expired", &got)
	check(t, err)
	if hit || got != 42 {
		t.Fatal(hit, got)
	}
	check(t, s.CacheClear(""))
	hit, err = s.CacheGet("", "courses", &got)
	check(t, err)
	if hit {
		t.Fatal("not cleared")
	}
	hit, err = s.CacheGet("other", "courses", &got)
	check(t, err)
	if !hit {
		t.Fatal("cleared other profile")
	}
}

func TestRejectTraversalAndCorruptData(t *testing.T) {
	s := testStore(t)
	for _, p := range []string{".", "..", "../other", "a/b", "a b", `a\b`} {
		var app *model.AppError
		if err := s.CacheClear(p); !errors.As(err, &app) || app.Code != model.ErrInvalidArgs {
			t.Fatalf("accepted profile %q", p)
		}
	}
	if s.CacheSet("", "../session", 123, time.Hour) == nil {
		t.Fatal("accepted unsafe key")
	}
	check(t, s.SaveProfileConfig("", model.ProfileConfig{}))
	check(t, os.WriteFile(filepath.Join(s.ConfigDir, "profiles", "default", "config.json"), []byte("{"), 0600))
	if _, err := s.LoadProfileConfig(""); err == nil {
		t.Fatal("ignored corrupt config")
	}
}
