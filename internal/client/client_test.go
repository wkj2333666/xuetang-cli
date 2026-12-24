package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

const (
	student = model.CourseTypeStudent
	teacher = model.CourseTypeTeacher
	success = `{"result":"success"}`
)

type session struct {
	client                        *http.Client
	token                         string
	lang                          model.Language
	ensured, refreshed, persisted int
}

func (s *session) HTTPClient() *http.Client            { return s.client }
func (s *session) CSRFToken() string                   { return s.token }
func (s *session) Language() model.Language            { return s.lang }
func (s *session) SetLanguage(l model.Language)        { s.lang = l }
func (s *session) EnsureSession(context.Context) error { s.ensured++; s.token = "old"; return nil }
func (s *session) RefreshSession(context.Context) error {
	s.refreshed++
	s.token = "new+token"
	return nil
}
func (s *session) PersistSession() error { s.persisted++; return nil }

func mock(t *testing.T, handler http.Handler) (*Client, *session) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	s := &session{client: srv.Client(), lang: model.LanguageZH}
	return New(s, Options{LearnBaseURL: srv.URL, RegistrarBaseURL: srv.URL, MaxConcurrency: 2, IncludeRawHTML: true}), s
}

func fixture(t *testing.T, mux *http.ServeMux, pattern, body string, checks ...func(*http.Request)) {
	t.Helper()
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("_csrf") != "old" {
			t.Errorf("missing CSRF on %s", pattern)
		}
		for _, check := range checks {
			check(r)
		}
		io.WriteString(w, body)
	})
}

func fields(t *testing.T, pairs ...string) func(*http.Request) {
	return func(r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(r.URL.Path, err)
			return
		}
		for i := 0; i < len(pairs); i += 2 {
			if got := r.PostFormValue(pairs[i]); got != pairs[i+1] {
				t.Errorf("%s: field %s got %q want %q", r.URL.Path, pairs[i], got, pairs[i+1])
			}
		}
	}
}
func coursePage(t *testing.T) func(*http.Request) {
	return fields(t, "aoData", `[{"name":"wlkcid","value":"c"}]`)
}
func query(t *testing.T, pairs ...string) func(*http.Request) {
	return func(r *http.Request) {
		for i := 0; i < len(pairs); i += 2 {
			if got := r.URL.Query().Get(pairs[i]); got != pairs[i+1] {
				t.Errorf("%s: %s=%q", r.URL.Path, pairs[i], got)
			}
		}
	}
}
func requireCode(t *testing.T, err error, code model.ErrorCode) *model.AppError {
	t.Helper()
	var e *model.AppError
	if !errors.As(err, &e) || e.Code != code || e.ExitCode != model.ExitCodeFor(code) {
		t.Fatalf("got %v, want %s", err, code)
	}
	return e
}

func TestSessionRetry(t *testing.T) {
	for _, mode := range []string{"403", "redirect", "persistent", "upstream"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			c, s := mock(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/login_timeout" {
					return
				}
				calls.Add(1)
				query(t, "a", "&")(r)
				fields(t, "field", "test")(r)
				if mode == "upstream" {
					w.WriteHeader(502)
					return
				}
				if r.URL.Query().Get("_csrf") == "old" || mode == "persistent" {
					if mode == "redirect" {
						http.Redirect(w, r, "/login_timeout", http.StatusFound)
					} else {
						w.WriteHeader(403)
					}
					return
				}
				query(t, "_csrf", "new+token")(r)
				io.WriteString(w, success)
			}))
			err := c.mutate(t.Context(), "/test?a=%26&_csrf=stale", form(map[string]string{"field": "test"}))
			if mode == "upstream" {
				requireCode(t, err, model.ErrUpstream)
				if s.refreshed != 0 {
					t.Fatal("refreshed")
				}
				return
			}
			if mode == "persistent" {
				requireCode(t, err, model.ErrAuthRequired)
			} else if err != nil {
				t.Fatal(err)
			}
			if s.ensured != 1 || s.refreshed != 1 || calls.Load() != 2 {
				t.Fatal(s, calls.Load())
			}
		})
	}
}

func TestConcurrentRefresh(t *testing.T) {
	c, s := mock(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("_csrf") == "old" {
			w.WriteHeader(403)
			return
		}
		io.WriteString(w, success)
	}))
	if err := c.parallel(t.Context(), 20, func(int) error { return c.mutate(t.Context(), "/test", nil) }); err != nil || s.refreshed != 1 {
		t.Fatal(err, s.refreshed)
	}
}

func TestCourseEndpoints(t *testing.T) {
	mux := http.NewServeMux()
	fixture(t, mux, "GET /f/wlxt/index/course/{role}/", `<a class="user-log"> Example </a><div class="fl up-img-info"><p></p><p><label> Test Department </label></p></div>`)
	for _, path := range []string{"/b/wlxt/kc/v_wlkc_xs_xktjb_coassb/queryxnxq", "/b/kc/v_wlkc_jsb_jbxxb/queryxnxq"} {
		fixture(t, mux, "GET "+path, `[null,"","  ","term"]`)
	}
	fixture(t, mux, "GET /b/kc/zhjw_v_code_xnxq/getCurrentAndNextSemester", `{"message":"success","result":{"id":"term","kssj":"2024-01-01","jssj":"2024-04-01","xnxq":"2023-2024-2"}}`)
	for i, path := range []string{"/b/wlxt/kc/v_wlkc_xs_xkb_kcb_extend/student/loadCourseBySemesterId/term/zh", "/b/kc/v_wlkc_kcb/queryAsorCoCourseList/term/0", "/b/kc/v_wlkc_kcb/queryAsorCoCourseList/term/1"} {
		fixture(t, mux, "GET "+path, fmt.Sprintf(`{"message":"success","resultList":[{"wlkcid":"c%d","zywkcm":"A &amp; B","kcm":"课","ywkcm":"Course","jsm":"Example","kxh":"3","kch":"abc"}]}`, i))
	}
	mux.HandleFunc("GET /b/kc/v_wlkc_xk_sjddb/detail", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") == "c2" {
			w.WriteHeader(500)
			return
		}
		io.WriteString(w, `["Room A"]`)
	})
	fixture(t, mux, "POST /b/wlxt/kc/wlkc_kcpxb/addorUpdate", success, func(r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if string(b) != `[{"wlkcid":"b","xh":1},{"wlkcid":"a","xh":2}]` || r.Header.Get("Content-Type") != "application/json" {
			t.Error(string(b))
		}
	})
	fixture(t, mux, "POST /b/wlxt/qz/v_wlkc_qzcyb/xsxx/teacher/pageXsList", `{"result":"success","object":{"aaData":[{"ryh":"synthetic","xm":"Example","bm":"Group"}]}}`, coursePage(t))
	fixture(t, mux, "POST /f/wlxt/common/language", "", query(t, "websiteShowLanguage", "en_US"))
	c, s := mock(t, mux)
	ctx := t.Context()
	for i, role := range []model.CourseType{student, teacher} {
		user, err := c.GetUserInfo(ctx, role)
		if err != nil || user.Name != "Example" || user.Department != "Test Department" {
			t.Fatal(user, err)
		}
		ids, err := c.GetSemesterIDList(ctx, role)
		if err != nil || len(ids) != 1 || ids[0] != "term" {
			t.Fatal(ids, err)
		}
		courses, err := c.GetCourseList(ctx, "term", role)
		if err != nil || len(courses) != i+1 || courses[0].CourseIndex != 3 || courses[0].Name != "A & B" || strings.Join(courses[0].TimeAndLocation, "") != "Room A" || courses[0].CourseType != role {
			t.Fatal(courses, err)
		}
	}
	term, err := c.GetCurrentSemester(ctx)
	if err != nil || term.Type != model.SemesterSpring || term.StartYear != 2023 || term.EndYear != 2024 {
		t.Fatal(term, err)
	}
	if err = c.SortCourses(ctx, []string{"b", "a"}); err != nil {
		t.Fatal(err)
	}
	students, err := c.GetStudentList(ctx, "c")
	if err != nil || len(students) != 1 || students[0].StudentID != "synthetic" || students[0].ClassName != "Group" {
		t.Fatal(students, err)
	}
	if err = c.SetLanguage(ctx, model.LanguageEN); err != nil || s.lang != model.LanguageEN || s.persisted != 1 {
		t.Fatal(s, err)
	}
	requireCode(t, c.SetLanguage(ctx, "other"), model.ErrInvalidArgs)
}

func TestResolveCourse(t *testing.T) {
	courses := []model.CourseInfo{{ID: "a", Name: "Math", CourseNumber: "N", EnglishName: "Algebra", ChineseName: "代数"}, {ID: "N", Name: "Math II", CourseNumber: "B", TeacherName: "Example"}}
	for q, id := range map[string]string{"a": "a", "N": "N", "B": "N", "mATH": "a", "algeBra": "a", "代": "a", "ii": "N"} {
		got, err := ResolveCourse(courses, q)
		if err != nil || got.ID != id {
			t.Error(q, got, err)
		}
	}
	_, err := ResolveCourse(courses, "missing")
	requireCode(t, err, model.ErrNotFound)
	_, err = ResolveCourse(courses, "ath")
	app := requireCode(t, err, model.ErrAmbiguousCourse)
	details := app.Details.([]map[string]string)
	if len(details) != 2 || details[1]["teacher_name"] != "Example" || len(details[0]) != 4 {
		t.Error(details)
	}
}

func TestRedirectPrivacy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Referer() != "" || r.URL.Query().Has("_csrf") {
			t.Error("forwarded private request data")
		}
		io.WriteString(w, success)
	}))
	defer target.Close()
	c, _ := mock(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	if err := c.mutate(t.Context(), "/redirect", nil); err != nil {
		t.Fatal(err)
	}
	requireCode(t, c.mutate(t.Context(), "/redirect", form(map[string]string{"body": "test"})), model.ErrUpstream)
}

func TestMalformedResponses(t *testing.T) {
	for _, payload := range []string{"<html>timeout</html>", `[]{}`, `{"result":"failed","object":[]}`, `{"object":{"rows":[1]}}`, `{"object":"bad"}`} {
		c, _ := mock(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, payload) }))
		_, err := c.GetStudentList(t.Context(), "c")
		requireCode(t, err, model.ErrUpstream)
	}
}

func TestDefaultsAndCancellation(t *testing.T) {
	c := New(&session{}, Options{})
	if c.opts.MaxConcurrency != 6 || c.opts.LearnBaseURL != "https://learn.tsinghua.edu.cn" || c.opts.RegistrarBaseURL != "https://zhjw.cic.tsinghua.edu.cn" || c.raw("html") != "" || !strings.Contains(c.preview("f", "kcwj", student), "pageType=first") {
		t.Fatal(c.opts)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := c.parallel(ctx, 30, func(int) error { t.Error("ran work after cancellation"); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
