// Package store provides private, profile-scoped JSON storage for xt-cli.
package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

const DefaultProfile = "default"

type Store struct {
	ConfigDir, StateDir, CacheDir string
}

func NewStoreWithDirs(configDir, stateDir, cacheDir string) *Store {
	return &Store{configDir, stateDir, cacheDir}
}

func resolve(kind string, fallback func() (string, error)) (string, error) {
	if dir := os.Getenv("XT_CLI_" + kind + "_DIR"); dir != "" {
		return dir, nil
	}
	dir := os.Getenv("XDG_" + kind + "_HOME")
	if dir == "" {
		var err error
		dir, err = fallback()
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "xt-cli"), nil
}

func NewStore() (*Store, error) {
	config, err := resolve("CONFIG", os.UserConfigDir)
	if err != nil {
		return nil, err
	}
	state := config
	if runtime.GOOS == "linux" || os.Getenv("XT_CLI_STATE_DIR") != "" || os.Getenv("XDG_STATE_HOME") != "" {
		state, err = resolve("STATE", func() (string, error) {
			home, err := os.UserHomeDir()
			return filepath.Join(home, ".local", "state"), err
		})
		if err != nil {
			return nil, err
		}
	}
	cache, err := resolve("CACHE", os.UserCacheDir)
	if err != nil {
		return nil, err
	}
	return NewStoreWithDirs(config, state, cache), nil
}

var validName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func profileDir(root, profile string) (string, error) {
	if profile == "" {
		profile = DefaultProfile
	}
	if !validName.MatchString(profile) || profile == "." || profile == ".." || !filepath.IsLocal(profile) {
		return "", model.NewAppError(model.ErrInvalidArgs, "invalid profile name")
	}
	return filepath.Join(root, "profiles", profile), nil
}

// Missing files describe empty state. Malformed files are never treated as missing.
func load[T any](root, profile, name string) (T, error) {
	var v T
	dir, err := profileDir(root, profile)
	if err != nil {
		return v, err
	}
	b, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal(b, &v); err != nil {
		var zero T
		return zero, err
	}
	return v, nil
}

func save(root, profile, name string, v any) error {
	dir, err := profileDir(root, profile)
	if err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, name), v, false)
}

func writeJSON(path string, v any, exclusive bool) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err = os.Chmod(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if exclusive {
		return os.Link(f.Name(), path)
	}
	return os.Rename(f.Name(), path)
}

func remove(root, profile, name string) error {
	dir, err := profileDir(root, profile)
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (s *Store) LoadProfileConfig(profile string) (model.ProfileConfig, error) {
	return load[model.ProfileConfig](s.ConfigDir, profile, "config.json")
}

func (s *Store) SaveProfileConfig(profile string, c model.ProfileConfig) error {
	return save(s.ConfigDir, profile, "config.json", c)
}

func (s *Store) LoadFingerprints(profile string) (model.FingerprintState, error) {
	return load[model.FingerprintState](s.StateDir, profile, "fingerprints.json")
}

func (s *Store) SaveFingerprints(profile string, f model.FingerprintState) error {
	return save(s.StateDir, profile, "fingerprints.json", f)
}

// InitFingerprints publishes one complete file even when several CLI processes
// start with a new profile at the same time.
func (s *Store) InitFingerprints(profile string, f model.FingerprintState) (model.FingerprintState, error) {
	dir, err := profileDir(s.StateDir, profile)
	if err != nil {
		return model.FingerprintState{}, err
	}
	err = writeJSON(filepath.Join(dir, "fingerprints.json"), f, true)
	if errors.Is(err, fs.ErrExist) {
		return s.LoadFingerprints(profile)
	}
	return f, err
}

func (s *Store) ClearFingerprints(profile string) error {
	return remove(s.StateDir, profile, "fingerprints.json")
}

func (s *Store) LoadSession(profile string) (model.SessionState, error) {
	return load[model.SessionState](s.StateDir, profile, "session.json")
}

func (s *Store) SaveSession(profile string, v model.SessionState) error {
	return save(s.StateDir, profile, "session.json", v)
}

func (s *Store) ClearSession(profile string) error {
	return remove(s.StateDir, profile, "session.json")
}

func (s *Store) LoadPendingDoubleAuth(profile string) (model.PendingDoubleAuth, error) {
	return load[model.PendingDoubleAuth](s.StateDir, profile, "pending_2fa.json")
}

func (s *Store) SavePendingDoubleAuth(profile string, v model.PendingDoubleAuth) error {
	return save(s.StateDir, profile, "pending_2fa.json", v)
}

func (s *Store) ClearPendingDoubleAuth(profile string) error {
	return remove(s.StateDir, profile, "pending_2fa.json")
}

type cacheEntry struct {
	ExpiresAt time.Time       `json:"expires_at"`
	Data      json.RawMessage `json:"data"`
}

func cacheName(key string) (string, error) {
	if !validName.MatchString(key) || !filepath.IsLocal(key+".json") {
		return "", model.NewAppError(model.ErrInvalidArgs, "invalid cache key")
	}
	return filepath.Join("cache", key+".json"), nil
}

func (s *Store) CacheGet(profile, key string, dst any) (bool, error) {
	name, err := cacheName(key)
	if err != nil {
		return false, err
	}
	entry, err := load[cacheEntry](s.CacheDir, profile, name)
	if err != nil || !time.Now().Before(entry.ExpiresAt) {
		return false, err
	}
	if err = json.Unmarshal(entry.Data, dst); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) CacheSet(profile, key string, val any, ttl time.Duration) error {
	name, err := cacheName(key)
	if err != nil {
		return err
	}
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return save(s.CacheDir, profile, name, cacheEntry{time.Now().UTC().Add(ttl), b})
}

func (s *Store) CacheClear(profile string) error {
	dir, err := profileDir(s.CacheDir, profile)
	if err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(dir, "cache"))
}
