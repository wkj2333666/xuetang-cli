package client

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

// DownloadFile accepts an explicit destination file or a directory (existing
// or ending with a separator). For directories the server filename takes priority.
func (c *Client) DownloadFile(ctx context.Context, downloadURL, destPath, fallbackName string, skipIfExists bool) (*model.DownloadResult, error) {
	resp, err := c.fetchWithToken(ctx, "GET", downloadURL, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	info, _ := os.Stat(destPath)
	if destPath == "" || strings.HasSuffix(destPath, string(os.PathSeparator)) || (info != nil && info.IsDir()) {
		_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
		if name := params["filename"]; name != "" {
			fallbackName = name
		}
		destPath = filepath.Join(destPath, parser.SanitizeFilename(fallbackName))
	}
	dir, name := filepath.Split(destPath)
	if dir == "" {
		dir = "."
	}
	root, err := openOutput(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	result := &model.DownloadResult{URL: downloadURL, Path: destPath, FileName: name}
	if skipIfExists && existing(root, name, resp.ContentLength, result) {
		return result, nil
	}
	if err := writeDownload(root, name, resp, result); err != nil {
		return nil, err
	}
	return result, nil
}

func openOutput(dir string) (*os.Root, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

func existing(root *os.Root, path string, size int64, result *model.DownloadResult) bool {
	info, err := root.Lstat(path)
	if err == nil && info.Mode().IsRegular() && (size < 0 || (size > 0 && info.Size() == size)) {
		result.Skipped = true
		result.Bytes = info.Size()
		return true
	}
	return false
}

func writeDownload(root *os.Root, path string, resp *http.Response, result *model.DownloadResult) error {
	temp := filepath.Join(filepath.Dir(path), ".xt-"+rand.Text())
	f, err := root.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer func() { _ = root.Remove(temp) }()
	n, err := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if resp.ContentLength >= 0 && n != resp.ContentLength {
		return io.ErrUnexpectedEOF
	}
	if err = root.Rename(temp, path); err != nil {
		return err
	}
	result.Bytes = n
	return nil
}

func (c *Client) SyncCourseFiles(ctx context.Context, course model.CourseInfo, outputDir, categoryFilter string, role model.CourseType) (*model.SyncResult, error) {
	files, err := c.GetFileList(ctx, course.ID, role)
	if err != nil {
		return nil, err
	}
	root, err := openOutput(outputDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	result := &model.SyncResult{CourseID: course.ID, CourseName: course.Name, OutputDir: outputDir, Files: []model.DownloadResult{}}
	type job struct {
		file     model.CourseFile
		path     string
		download model.DownloadResult
		err      error
		started  bool
	}
	var jobs []job
	used := map[string]bool{}
	for _, file := range files {
		category, id := "uncategorized", ""
		if file.Category != nil {
			category, id = file.Category.Title, file.Category.ID
		}
		if categoryFilter != "" && id != categoryFilter && !strings.Contains(strings.ToLower(category), strings.ToLower(categoryFilter)) {
			continue
		}
		dir := parser.SanitizeFilename(category)
		name := parser.SanitizeFilename(file.Title)
		path := filepath.Join(dir, name)
		// Resolve collisions before dispatch, so workers never race to replace a file.
		for i := 2; used[path]; i++ {
			ext := filepath.Ext(name)
			path = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext))
		}
		used[path] = true
		jobs = append(jobs, job{file: file, path: path, download: model.DownloadResult{
			URL:      file.DownloadURL,
			Path:     filepath.Join(outputDir, path),
			FileName: filepath.Base(path),
		}})
	}
	err = c.parallel(ctx, len(jobs), func(i int) error {
		j := &jobs[i]
		j.started = true
		if j.file.RawSize > 0 && existing(root, j.path, j.file.RawSize, &j.download) {
			return nil
		}
		if j.err = root.MkdirAll(filepath.Dir(j.path), 0755); j.err != nil {
			return nil
		}
		resp, e := c.fetchWithToken(ctx, "GET", j.file.DownloadURL, nil)
		if e != nil {
			j.err = e
			return nil
		}
		defer func() { _ = resp.Body.Close() }()
		if j.file.RawSize <= 0 && existing(root, j.path, resp.ContentLength, &j.download) {
			return nil
		}
		j.err = writeDownload(root, j.path, resp, &j.download)
		return nil
	})
	for _, j := range jobs {
		switch {
		case !j.started:
			continue
		case j.err != nil:
			result.Failed++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", j.path, j.err))
			continue
		case j.download.Skipped:
			result.Skipped++
		default:
			result.Downloaded++
		}
		result.Files = append(result.Files, j.download)
	}
	return result, err
}
