package client

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func TestCalendar(t *testing.T) {
	var tickets, logins, calls atomic.Int32
	mux := http.NewServeMux()
	fixture(t, mux, "POST /b/wlxt/common/auth/gnt", ` "ticket+value" `, fields(t, "appId", "ALL_ZHJW"), func(*http.Request) { tickets.Add(1) })
	mux.HandleFunc("GET /j_acegi_login.do", func(w http.ResponseWriter, r *http.Request) {
		logins.Add(1)
		query(t, "ticket", "ticket+value", "url", "/")(r)
		if r.URL.Query().Has("_csrf") {
			t.Error("CSRF sent to registrar")
		}
	})
	mux.HandleFunc("GET /jxmh_out.do", func(w http.ResponseWriter, r *http.Request) {
		idx := int(calls.Add(1)) - 1
		ranges := [][3]string{{"20240101", "20240129", "bks"}, {"20240130", "20240227", "bks"}, {"20240228", "20240310", "bks"}, {"20240229", "20240229", "yjs"}}
		if idx >= len(ranges) {
			t.Error("too many chunks")
			return
		}
		chunk := ranges[idx]
		query(t, "p_start_date", chunk[0], "p_end_date", chunk[1], "m", chunk[2]+"_jxrl_all", "jsoncallback", "xt_cli_jsonp")(r)
		fmt.Fprintf(w, `xt_cli_jsonp([{"dd":"A","fl":"class","kssj":"08:00","jssj":"09:00","nq":"20240101","nr":"Shared"},{"nq":"%s","nr":"Other"}]);`, chunk[0])
	})
	c, _ := mock(t, mux)
	for _, r := range [][2]string{{"20240103", "20240101"}, {"20240230", "20240301"}, {"2024-01-01", "20240102"}} {
		_, err := c.GetCalendar(t.Context(), r[0], r[1], false)
		requireCode(t, err, model.ErrInvalidArgs)
	}
	events, err := c.GetCalendar(t.Context(), "20240101", "20240310", false)
	if err != nil || len(events) != 4 || events[0].Location != "A" || events[3].Date != "20240228" || tickets.Load() != 1 || logins.Load() != 1 || calls.Load() != 3 {
		t.Fatal(events, err, tickets.Load(), logins.Load(), calls.Load())
	}
	if _, err = c.GetCalendar(t.Context(), "20240229", "20240229", true); err != nil || calls.Load() != 4 {
		t.Error(err)
	}
}

func TestDownload(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /file", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="fallback"; filename*=UTF-8''%E8%AE%B2%E4%B9%89.pdf`)
		io.WriteString(w, "abc")
	})
	mux.HandleFunc("GET /traversal", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="../../escape"`)
		io.WriteString(w, "data")
	})
	mux.HandleFunc("GET /short", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		io.WriteString(w, "incomplete")
	})
	mux.HandleFunc("GET /unknown", func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		io.WriteString(w, "another")
	})
	c, _ := mock(t, mux)
	ctx := t.Context()
	dir := t.TempDir()
	got, err := c.DownloadFile(ctx, "/file", dir, "fallback", true)
	if err != nil || got.FileName != "讲义.pdf" || got.Bytes != 3 || got.Skipped {
		t.Fatal(got, err)
	}
	for _, path := range []string{"/file", "/unknown"} {
		again, err := c.DownloadFile(ctx, path, dir, "讲义.pdf", true)
		if err != nil || !again.Skipped || again.Bytes != 3 {
			t.Fatal(again, err)
		}
	}
	if _, err := c.DownloadFile(ctx, "/short", got.Path, "", false); err == nil {
		t.Fatal("accepted truncated response")
	}
	data, err := os.ReadFile(got.Path)
	if err != nil || string(data) != "abc" {
		t.Fatal(string(data), err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatal("leaked temp file", entries)
	}
	traversal, err := c.DownloadFile(ctx, "/traversal", dir, "", false)
	if err != nil || filepath.Dir(traversal.Path) != dir || strings.Contains(traversal.FileName, "..") {
		t.Fatal(traversal, err)
	}
	explicit := filepath.Join(dir, "new", "path", "file")
	result, err := c.DownloadFile(ctx, "/file", explicit, "", false)
	if err != nil || result.Path != explicit {
		t.Error(result, err)
	}
	_, err = c.DownloadFile(ctx, "https://example.invalid/file", dir, "", false)
	requireCode(t, err, model.ErrInvalidArgs)
}

func TestSync(t *testing.T) {
	mux := http.NewServeMux()
	var downloads atomic.Int32
	fixture(t, mux, "GET /b/wlxt/kj/wlkc_kjflb/student/pageList", `{"object":{"rows":[{"kjflid":"a","bt":"Slides"},{"kjflid":"b","bt":"Other"}]}}`)
	fixture(t, mux, "GET /b/wlxt/kj/wlkc_kjxxb/student/kjxxbByWlkcidAndSizeForStudent", `{"object":{"resultsList":[{"kjxxid":"one","wjid":"one","bt":"topic.txt","wjdx":3,"kjflid":"a"},{"kjxxid":"two","wjid":"two","bt":"topic.txt","wjdx":3,"kjflid":"a"},{"kjxxid":"bad","wjid":"bad","bt":"../bad.txt","wjdx":4,"kjflid":"b"}]}}`)
	mux.HandleFunc("GET /b/wlxt/kj/wlkc_kjxxb/student/downloadFile", func(w http.ResponseWriter, r *http.Request) {
		downloads.Add(1)
		id := r.URL.Query().Get("wjid")
		if id == "bad" {
			w.WriteHeader(500)
			return
		}
		io.WriteString(w, id)
	})
	c, _ := mock(t, mux)
	course := model.CourseInfo{ID: "c", Name: "Example"}
	dir := t.TempDir()
	first, err := c.SyncCourseFiles(t.Context(), course, dir, "lid", student)
	if err != nil || first.Downloaded != 2 || first.Failed != 0 || len(first.Files) != 2 || downloads.Load() != 2 {
		t.Fatal(first, err)
	}
	for i, f := range first.Files {
		data, err := os.ReadFile(f.Path)
		if err != nil || string(data) != []string{"one", "two"}[i] || filepath.Dir(f.Path) != filepath.Join(dir, "Slides") {
			t.Error(f, err)
		}
	}
	second, err := c.SyncCourseFiles(t.Context(), course, dir, "a", student)
	if err != nil || second.Skipped != 2 || downloads.Load() != 2 {
		t.Fatal(second, err)
	}
	if err = os.Truncate(first.Files[0].Path, 1); err != nil {
		t.Fatal(err)
	}
	third, err := c.SyncCourseFiles(t.Context(), course, dir, "", student)
	if err != nil || third.Downloaded != 1 || third.Skipped != 1 || third.Failed != 1 || len(third.Errors) != 1 || downloads.Load() != 4 {
		t.Fatal(third, err)
	}
}
