package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func makeTarGz(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, name string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestIsNewerVersion(t *testing.T) {
	cases := []struct {
		cur, lat string
		want     bool
	}{
		{"v0.1.0", "v0.1.1", true},
		{"v0.1.1", "v0.1.1", false},
		{"v0.2.0", "v0.1.1", false},
		{"v0.1.1-dev", "v0.1.1", true},
		{"dev", "v0.1.0", true},
		{"v0.1.0", "v1.0.0", true},
	}
	for _, tc := range cases {
		if got := isNewerVersion(tc.cur, tc.lat); got != tc.want {
			t.Errorf("isNewerVersion(%q, %q) = %v, want %v", tc.cur, tc.lat, got, tc.want)
		}
	}
}

func TestRunUpdateTarGzAndChecksums(t *testing.T) {
	newBin := []byte("#!/bin/sh\necho updated-v0.2.0\n")
	archive := makeTarGz(t, "xt-cli", newBin)
	sum := sha256.Sum256(archive)
	hash := hex.EncodeToString(sum[:])

	tamperChecksum := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/xuetang-cli/releases/latest", "/repos/example/xuetang-cli/releases/tags/v0.2.0":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.2.0",
				"html_url": srv.URL + "/releases/tag/v0.2.0",
				"assets": []map[string]string{
					{"name": "xuetang-cli_0.2.0_linux_amd64.tar.gz", "browser_download_url": srv.URL + "/dl/archive"},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/checksums.txt"},
				},
			})
		case "/dl/archive":
			_, _ = w.Write(archive)
		case "/dl/checksums.txt":
			h := hash
			if tamperChecksum {
				h = "0000000000000000000000000000000000000000000000000000000000000000"
			}
			_, _ = fmt.Fprintf(w, "%s  xuetang-cli_0.2.0_linux_amd64.tar.gz\n", h)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	exePath := filepath.Join(t.TempDir(), "xt-cli")
	if err := os.WriteFile(exePath, []byte("old-binary"), 0755); err != nil {
		t.Fatal(err)
	}

	// 1. Check only
	res, err := runUpdate(t.Context(), updateConfig{
		repo: "example/xuetang-cli", apiBaseURL: srv.URL, checkOnly: true,
		currentVersion: "v0.1.0", goos: "linux", goarch: "amd64", executablePath: exePath,
	})
	if err != nil || !res.UpdateAvailable || res.Updated || res.LatestVersion != "v0.2.0" {
		t.Fatalf("checkOnly failed: res=%+v err=%v", res, err)
	}

	// 2. Checksum mismatch must fail and leave binary untouched
	tamperChecksum = true
	_, err = runUpdate(t.Context(), updateConfig{
		repo: "example/xuetang-cli", apiBaseURL: srv.URL,
		currentVersion: "v0.1.0", goos: "linux", goarch: "amd64", executablePath: exePath,
	})
	var appErr *model.AppError
	if !errors.As(err, &appErr) || appErr.Code != model.ErrUpstream {
		t.Fatalf("expected checksum mismatch ErrUpstream, got %v", err)
	}
	if data, _ := os.ReadFile(exePath); string(data) != "old-binary" {
		t.Fatalf("binary modified on checksum mismatch: %q", string(data))
	}

	// 3. Valid update replaces binary atomically
	tamperChecksum = false
	res, err = runUpdate(t.Context(), updateConfig{
		repo: "example/xuetang-cli", apiBaseURL: srv.URL,
		currentVersion: "v0.1.0", goos: "linux", goarch: "amd64", executablePath: exePath,
	})
	if err != nil || !res.Updated || res.SHA256 != hash {
		t.Fatalf("update failed: res=%+v err=%v", res, err)
	}
	if data, _ := os.ReadFile(exePath); !bytes.Equal(data, newBin) {
		t.Fatalf("updated binary mismatch: %q", string(data))
	}

	// 4. Already up-to-date skips unless --force
	res, err = runUpdate(t.Context(), updateConfig{
		repo: "example/xuetang-cli", apiBaseURL: srv.URL,
		currentVersion: "v0.2.0", goos: "linux", goarch: "amd64", executablePath: exePath,
	})
	if err != nil || res.UpdateAvailable || res.Updated {
		t.Fatalf("expected no-op when up to date, got res=%+v err=%v", res, err)
	}
}

func TestRunUpdateWindowsZipAndCLI(t *testing.T) {
	newBin := []byte("MZ-fake-windows-binary")
	archive := makeZip(t, "xt-cli.exe", newBin)
	sum := sha256.Sum256(archive)
	hash := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/example/xuetang-cli/releases/tags/v0.2.0":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v0.2.0",
				"html_url": srv.URL + "/releases/tag/v0.2.0",
				"assets": []map[string]string{
					{"name": "xuetang-cli_0.2.0_windows_amd64.zip", "browser_download_url": srv.URL + "/dl/win.zip"},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/checksums.txt"},
				},
			})
		case "/dl/win.zip":
			_, _ = w.Write(archive)
		case "/dl/checksums.txt":
			_, _ = fmt.Fprintf(w, "%s  xuetang-cli_0.2.0_windows_amd64.zip\n", hash)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	exePath := filepath.Join(t.TempDir(), "xt-cli.exe")
	if err := os.WriteFile(exePath, []byte("old-win"), 0755); err != nil {
		t.Fatal(err)
	}
	res, err := runUpdate(t.Context(), updateConfig{
		repo: "example/xuetang-cli", apiBaseURL: srv.URL, targetVersion: "0.2.0",
		currentVersion: "v0.1.0", goos: "windows", goarch: "amd64", executablePath: exePath,
	})
	if err != nil || !res.Updated {
		t.Fatalf("windows update failed: res=%+v err=%v", res, err)
	}
	if data, _ := os.ReadFile(exePath); !bytes.Equal(data, newBin) {
		t.Fatalf("windows binary mismatch: %q", string(data))
	}

	// Verify CLI wiring (`xt-cli update --check --json`)
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), []string{"update", "--check", "--repo", "example/xuetang-cli", "--version", "v0.2.0", "--api-base-url", srv.URL, "--json"}, bytes.NewReader(nil), &stdout, &stderr)
	if code != 0 || !bytes.Contains(stdout.Bytes(), []byte(`"latest_version":"v0.2.0"`)) {
		t.Fatalf("cli update --check failed: code=%d out=%s err=%s", code, stdout.String(), stderr.String())
	}
}
