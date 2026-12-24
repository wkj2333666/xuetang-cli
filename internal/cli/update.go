package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/version"
)

const (
	defaultUpdateRepo   = "wkj2333666/xuetang-cli"
	defaultGitHubAPIURL = "https://api.github.com"
	maxArchiveBytes     = 128 << 20 // 128 MiB safety cap
	maxBinaryBytes      = 128 << 20
)

type updateResult struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	UpdateAvailable bool   `json:"update_available"`
	Updated         bool   `json:"updated"`
	Path            string `json:"path,omitempty"`
	Asset           string `json:"asset,omitempty"`
	SHA256          string `json:"sha256,omitempty"`
	ReleaseURL      string `json:"release_url,omitempty"`
	Hint            string `json:"hint,omitempty"`
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

type updateConfig struct {
	repo           string
	apiBaseURL     string
	targetVersion  string
	checkOnly      bool
	force          bool
	currentVersion string
	goos           string
	goarch         string
	executablePath string
	httpClient     *http.Client
}

func (a *app) updateCommand() {
	var checkOnly, force bool
	var targetVersion, repo, apiBaseURL string
	cmd := a.add(a.root, "update", "Check for or install a newer xt-cli release", func(ctx context.Context, _ []string) (any, error) {
		return runUpdate(ctx, updateConfig{
			repo:           repo,
			apiBaseURL:     apiBaseURL,
			targetVersion:  targetVersion,
			checkOnly:      checkOnly,
			force:          force,
			currentVersion: version.Current().Version,
			goos:           runtime.GOOS,
			goarch:         runtime.GOARCH,
		})
	})
	cmd.Flags().BoolVar(&checkOnly, "check", false, "Only check for updates without modifying the binary")
	cmd.Flags().BoolVar(&force, "force", false, "Reinstall even if already on the target or newer version")
	cmd.Flags().StringVar(&targetVersion, "version", "", "Install a specific release tag (e.g. v0.2.0)")
	cmd.Flags().StringVar(&repo, "repo", defaultUpdateRepo, "GitHub repository in owner/name format")
	cmd.Flags().StringVar(&apiBaseURL, "api-base-url", defaultGitHubAPIURL, "GitHub API base URL")
	_ = cmd.Flags().MarkHidden("api-base-url")
}

func runUpdate(ctx context.Context, cfg updateConfig) (*updateResult, error) {
	repo := strings.Trim(strings.TrimSpace(cfg.repo), "/")
	if parts := strings.Split(repo, "/"); len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return nil, invalid("expected --repo in owner/name format")
	}
	apiBase := strings.TrimRight(first(cfg.apiBaseURL, defaultGitHubAPIURL), "/")
	httpClient := cfg.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 60 * time.Second}
	}
	goos := first(cfg.goos, runtime.GOOS)
	goarch := first(cfg.goarch, runtime.GOARCH)
	curVer := first(cfg.currentVersion, version.Current().Version)

	endpoint := fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, repo)
	if tag := strings.TrimSpace(cfg.targetVersion); tag != "" {
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		endpoint = fmt.Sprintf("%s/repos/%s/releases/tags/%s", apiBase, repo, tag)
	}

	rel, err := fetchRelease(ctx, httpClient, endpoint)
	if err != nil {
		return nil, err
	}

	available := isNewerVersion(curVer, rel.TagName)
	assetName := expectedArchiveName(rel.TagName, goos, goarch)
	res := &updateResult{
		CurrentVersion:  curVer,
		LatestVersion:   rel.TagName,
		UpdateAvailable: available,
		Asset:           assetName,
		ReleaseURL:      rel.HTMLURL,
	}

	if cfg.checkOnly {
		return res, nil
	}
	if !available && !cfg.force && strings.TrimSpace(cfg.targetVersion) == "" {
		return res, nil
	}

	var assetURL, checksumsURL string
	for _, asset := range rel.Assets {
		switch asset.Name {
		case assetName:
			assetURL = asset.BrowserDownloadURL
		case "checksums.txt":
			checksumsURL = asset.BrowserDownloadURL
		}
	}
	if assetURL == "" {
		return nil, model.NewAppError(model.ErrNotFound, fmt.Sprintf("release %s does not include asset %s", rel.TagName, assetName))
	}
	if checksumsURL == "" {
		return nil, model.NewAppError(model.ErrUpstream, fmt.Sprintf("release %s is missing checksums.txt", rel.TagName))
	}

	checksumData, err := downloadBytes(ctx, httpClient, checksumsURL, 1<<20)
	if err != nil {
		return nil, err
	}
	expectedHash, ok := findChecksum(string(checksumData), assetName)
	if !ok {
		return nil, model.NewAppError(model.ErrUpstream, fmt.Sprintf("checksums.txt does not contain %s", assetName))
	}

	archiveData, err := downloadBytes(ctx, httpClient, assetURL, maxArchiveBytes)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(archiveData)
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, expectedHash) {
		return nil, model.NewAppError(model.ErrUpstream, fmt.Sprintf("SHA-256 mismatch for %s: expected %s, got %s", assetName, expectedHash, actualHash))
	}

	binName := "xt-cli"
	if goos == "windows" {
		binName = "xt-cli.exe"
	}
	var binData []byte
	if strings.HasSuffix(assetName, ".zip") {
		binData, err = extractFromZip(archiveData, binName)
	} else {
		binData, err = extractFromTarGz(archiveData, binName)
	}
	if err != nil {
		return nil, err
	}

	exePath := cfg.executablePath
	if exePath == "" {
		exePath, err = os.Executable()
		if err != nil {
			return nil, err
		}
		if resolved, resolveErr := filepath.EvalSymlinks(exePath); resolveErr == nil {
			exePath = resolved
		}
	}
	if err := replaceExecutable(exePath, binData, goos); err != nil {
		return nil, err
	}

	res.Updated = true
	res.Path = exePath
	res.SHA256 = actualHash
	res.Hint = "Run `xt-cli skill install --target <agent>` to refresh any installed agent skill."
	return res, nil
}

func fetchRelease(ctx context.Context, client *http.Client, endpoint string) (*ghRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, invalid("invalid release API URL")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "xt-cli/"+version.Current().Version)
	resp, err := client.Do(req)
	if err != nil {
		e := model.NewAppError(model.ErrNetwork, "failed to query GitHub releases")
		e.Retryable = true
		e.Cause = err
		return nil, e
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, model.NewAppError(model.ErrNotFound, "release not found")
	}
	if resp.StatusCode != http.StatusOK {
		e := model.NewAppError(model.ErrUpstream, fmt.Sprintf("GitHub API returned HTTP %d", resp.StatusCode))
		e.Retryable = resp.StatusCode >= 500
		return nil, e
	}
	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return nil, model.NewAppError(model.ErrUpstream, "invalid GitHub release response")
	}
	if rel.TagName == "" {
		return nil, model.NewAppError(model.ErrUpstream, "release response missing tag_name")
	}
	return &rel, nil
}

func downloadBytes(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, invalid("invalid download URL")
	}
	req.Header.Set("User-Agent", "xt-cli/"+version.Current().Version)
	resp, err := client.Do(req)
	if err != nil {
		e := model.NewAppError(model.ErrNetwork, "failed to download release asset")
		e.Retryable = true
		e.Cause = err
		return nil, e
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		e := model.NewAppError(model.ErrUpstream, fmt.Sprintf("asset download returned HTTP %d", resp.StatusCode))
		e.Retryable = resp.StatusCode >= 500
		return nil, e
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		e := model.NewAppError(model.ErrNetwork, "failed while reading release asset")
		e.Retryable = true
		e.Cause = err
		return nil, e
	}
	if int64(len(data)) > limit {
		return nil, model.NewAppError(model.ErrUpstream, "release asset exceeds size limit")
	}
	return data, nil
}

func expectedArchiveName(tag, goos, goarch string) string {
	ver := strings.TrimPrefix(tag, "v")
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("xuetang-cli_%s_%s_%s%s", ver, goos, goarch, ext)
}

func findChecksum(checksums, assetName string) (string, bool) {
	for _, line := range strings.Split(checksums, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.TrimPrefix(fields[1], "*") == assetName {
			return fields[0], true
		}
	}
	return "", false
}

func extractFromTarGz(archive []byte, binName string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, model.NewAppError(model.ErrUpstream, "invalid gzip archive")
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, model.NewAppError(model.ErrUpstream, "invalid tar archive")
		}
		if hdr.Typeflag == tar.TypeReg && filepath.Base(hdr.Name) == binName {
			data, err := io.ReadAll(io.LimitReader(tr, maxBinaryBytes+1))
			if err != nil {
				return nil, err
			}
			if int64(len(data)) > maxBinaryBytes {
				return nil, model.NewAppError(model.ErrUpstream, "extracted binary exceeds size limit")
			}
			return data, nil
		}
	}
	return nil, model.NewAppError(model.ErrUpstream, fmt.Sprintf("binary %s not found in archive", binName))
}

func extractFromZip(archive []byte, binName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, model.NewAppError(model.ErrUpstream, "invalid zip archive")
	}
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() && filepath.Base(f.Name) == binName {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			data, readErr := io.ReadAll(io.LimitReader(rc, maxBinaryBytes+1))
			_ = rc.Close()
			if readErr != nil {
				return nil, readErr
			}
			if int64(len(data)) > maxBinaryBytes {
				return nil, model.NewAppError(model.ErrUpstream, "extracted binary exceeds size limit")
			}
			return data, nil
		}
	}
	return nil, model.NewAppError(model.ErrUpstream, fmt.Sprintf("binary %s not found in archive", binName))
}

func replaceExecutable(exePath string, binData []byte, goos string) error {
	dir := filepath.Dir(exePath)
	tmp, err := os.CreateTemp(dir, ".xt-cli-update-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if _, err := tmp.Write(binData); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0755); err != nil && goos != "windows" {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if goos == "windows" {
		backup := exePath + ".old"
		_ = os.Remove(backup)
		if _, statErr := os.Stat(exePath); statErr == nil {
			if err := os.Rename(exePath, backup); err != nil {
				return err
			}
		}
		if err := os.Rename(tmpPath, exePath); err != nil {
			_ = os.Rename(backup, exePath)
			return err
		}
		_ = os.Remove(backup)
		return nil
	}
	return os.Rename(tmpPath, exePath)
}

type semver struct {
	major, minor, patch int
	prerelease          string
}

func parseSemver(raw string) (semver, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "v")
	if idx := strings.IndexByte(s, '+'); idx >= 0 {
		s = s[:idx]
	}
	var pre string
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	min, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil {
		return semver{}, false
	}
	return semver{major: maj, minor: min, patch: pat, prerelease: pre}, true
}

func isNewerVersion(current, latest string) bool {
	lat, okLat := parseSemver(latest)
	if !okLat {
		return strings.TrimSpace(current) != strings.TrimSpace(latest)
	}
	cur, okCur := parseSemver(current)
	if !okCur {
		// Dev/untagged builds can always update to a release.
		return true
	}
	if cur.major != lat.major {
		return lat.major > cur.major
	}
	if cur.minor != lat.minor {
		return lat.minor > cur.minor
	}
	if cur.patch != lat.patch {
		return lat.patch > cur.patch
	}
	// Release version is newer than prerelease of the same numeric version.
	if cur.prerelease != "" && lat.prerelease == "" {
		return true
	}
	return false
}
