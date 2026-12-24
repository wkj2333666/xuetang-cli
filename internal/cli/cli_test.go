package cli_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emmansun/gmsm/sm2"
	"github.com/wkj2333666/xuetang-cli/internal/cli"
	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/store"
	"github.com/wkj2333666/xuetang-cli/skills"
)

type fixture struct {
	t                                     *testing.T
	args                                  []string
	input                                 string
	checks, submits, reads, trusts, sends atomic.Int32
	failFiles                             atomic.Bool
}

func isolated(t *testing.T) *fixture {
	t.Helper()
	for _, key := range []string{"CONFIG", "STATE", "CACHE"} {
		t.Setenv("XT_CLI_"+key+"_DIR", t.TempDir())
	}
	for _, key := range []string{"USERNAME", "PASSWORD", "TOTP_SECRET", "FORMAT", "PROFILE"} {
		t.Setenv("XT_CLI_"+key, "")
	}
	return &fixture{t: t}
}

func (f *fixture) run(exit int, args ...string) string {
	f.t.Helper()
	var out, errOut bytes.Buffer
	code := cli.Run(f.t.Context(), append(append([]string{}, f.args...), args...), strings.NewReader(f.input), &out, &errOut)
	if code != exit || errOut.Len() != 0 {
		f.t.Fatalf("%v: exit %d, want %d, stdout %s stderr %s", args, code, exit, out.String(), errOut.String())
	}
	return out.String()
}

func (f *fixture) json(exit int, args ...string) json.RawMessage {
	f.t.Helper()
	out := f.run(exit, append(args, "--json")...)
	var env struct {
		OK          bool
		Data, Error json.RawMessage
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.OK != (exit == 0) {
		f.t.Fatalf("%v: invalid envelope %s", args, out)
	}
	if exit != 0 {
		return env.Error
	}
	if len(env.Data) == 0 {
		f.t.Fatalf("%v: missing data", args)
	}
	return env.Data
}

func decode[T any](t *testing.T, data json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func (f *fixture) failure(exit int, code model.ErrorCode, args ...string) {
	f.t.Helper()
	e := decode[model.AppError](f.t, f.json(exit, args...))
	if e.Code != code {
		f.t.Fatalf("%v: got %s, want %s", args, e.Code, code)
	}
}

func services(t *testing.T) *fixture {
	f := isolated(t)
	t.Setenv("XT_CLI_USERNAME", "2025000001")
	t.Setenv("XT_CLI_PASSWORD", "synthetic-password")
	priv, err := sm2.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprintf("04%064x%064x", priv.X, priv.Y)
	var fingerprint atomic.Value
	id := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/login/form/"):
			fmt.Fprintf(w, `<input id="sm2publicKey" value="%s">`, key)
		case strings.HasSuffix(r.URL.Path, "/login/check"):
			fp := r.FormValue("fingerPrint")
			if fp == "" || r.FormValue("i_user") != "2025000001" || r.FormValue("i_pass") == "" || r.FormValue("i_pass") == "synthetic-password" {
				t.Error("missing login fields or unencrypted password")
			}
			if f.checks.Add(1) == 1 {
				fingerprint.Store(fp)
				http.SetCookie(w, &http.Cookie{Name: "pending", Value: "yes", Path: "/"})
				fmt.Fprint(w, "二次认证")
				return
			}
			if fp != fingerprint.Load() || r.FormValue("fingerGenPrint") != "trusted-device" || r.FormValue("fingerGenPrint3") != "trusted-device" {
				t.Error("missing trusted fingerprint pair")
			}
			fmt.Fprint(w, `<a href="?ticket=example">continue</a>`)
		case r.URL.Path == "/b/doubleAuth/login":
			if _, err := r.Cookie("pending"); err != nil {
				t.Error("lost pending session")
			}
			switch r.FormValue("action") {
			case "FIND_APPROACHES":
				fmt.Fprint(w, `{"result":"success","object":{"phone":"***01","hasWeChatBool":true,"hasTotp":true}}`)
			case "SEND_CODE":
				f.sends.Add(1)
				if r.FormValue("type") != "mobile" {
					t.Error("wrong method")
				}
				fmt.Fprint(w, `{"result":"success"}`)
			case "VERITY_CODE", "VERITY_TOTP_CODE":
				if r.FormValue("action") == "VERITY_CODE" && r.FormValue("vericode") != "123456" {
					t.Error("wrong code")
				}
				fmt.Fprint(w, `{"result":"success","ticket":"example"}`)
			default:
				t.Error("unexpected 2FA action")
			}
		case strings.HasSuffix(r.URL.Path, "/saveFinger"):
			f.trusts.Add(1)
			if r.FormValue("fingerprint") != fingerprint.Load() {
				t.Error("wrong device")
			}
			fmt.Fprint(w, `{"result":"success","object":"trusted-device"}`)
		default:
			t.Errorf("unknown ID route %s", r.URL.Path)
		}
	}))
	learn := httptest.NewServer(http.HandlerFunc(f.learn))
	registrar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/j_acegi_login.do":
			if q.Get("ticket") != "registrar" {
				t.Error("missing registrar ticket")
			}
		case "/jxmh_out.do":
			start, err := time.Parse("20060102", q.Get("p_start_date"))
			if err != nil || q.Get("p_end_date") != start.AddDate(0, 0, 6).Format("20060102") {
				t.Error("bad calendar range")
			}
			if q.Get("m") == "yjs_jxrl_all" && q.Get("p_start_date") != "20260907" {
				t.Error("bad graduate date")
			}
			fmt.Fprint(w, `xt_cli_jsonp([{"nr":"Test course","dd":"Room 1"}])`)
		default:
			t.Error("unexpected registrar route")
		}
	}))
	t.Cleanup(id.Close)
	t.Cleanup(learn.Close)
	t.Cleanup(registrar.Close)
	f.args = []string{"--id-base-url", id.URL, "--learn-base-url", learn.URL, "--registrar-base-url", registrar.URL}
	return f
}

func (f *fixture) learn(w http.ResponseWriter, r *http.Request) {
	t := f.t
	path := r.URL.Path
	if strings.HasSuffix(path, "roaming_entry") {
		if r.URL.Query().Get("ticket") != "example" {
			t.Error("wrong ticket")
		}
		http.SetCookie(w, &http.Cookie{Name: "learn", Value: "ok", Path: "/"})
		return
	}
	if _, err := r.Cookie("learn"); err != nil {
		http.Error(w, "expired", http.StatusUnauthorized)
		return
	}
	if path == "/f/wlxt/index/course/student/" {
		fmt.Fprint(w, `<a class="user-log" href="?_csrf=test-token">Example</a>`)
		return
	}
	if r.URL.Query().Get("_csrf") != "test-token" {
		t.Error("missing token")
	}
	switch filepath.Base(path) {
	case "getCurrentAndNextSemester":
		f.reads.Add(1)
		fmt.Fprint(w, `{"result":{"id":"2026-2027-1"}}`)
	case "queryxnxq":
		fmt.Fprint(w, `["2026-2027-1"]`)
	case "zh", "en", "0", "1":
		fmt.Fprint(w, `[{"wlkcid":"c1","kcm":"Data","kch":"100"},{"wlkcid":"c2","kcm":"Data Systems","kch":"101"}]`)
	case "detail":
		if strings.Contains(path, "/zy/") {
			fmt.Fprint(w, `{"result":"success","msg":"<p>Instructions</p>"}`)
		} else {
			fmt.Fprint(w, "[]")
		}
	case "pageXsList":
		fmt.Fprint(w, `[{"xh":"2025000001"}]`)
	case "language":
		if r.URL.Query().Get("websiteShowLanguage") != "en_US" {
			t.Error("wrong language")
		}
	case "zyListWj":
		now := time.Now()
		fmt.Fprintf(w, `[{"xszyid":"h1","zyid":"base","bt":"Due","jzsj":%d},{"xszyid":"h2","jzsj":%d},{"xszyid":"h3","jzsj":%d},{"xszyid":"h4","jzsj":%d}]`, now.Add(6*time.Hour).Unix(), now.Add(-time.Hour).Unix(), now.Add(50*time.Hour).Unix(), now.Add(100*time.Hour).Unix())
	case "zyListYpg":
		fmt.Fprint(w, `[{"xszyid":"h5","zyid":"graded"}]`)
	case "zyListYjwg", "yxzylist", "pageListYjs", "pageListXsbyYgq":
		fmt.Fprint(w, "[]")
	case "viewCj":
		fmt.Fprint(w, `<div class="list fujian clearfix"><a href="/downloadFile?wjid=x">example.txt</a></div>`)
	case "tjzy":
		f.submits.Add(1)
		if r.Method != "POST" || r.ParseMultipartForm(4096) != nil || r.FormValue("xszyid") != "h1" || r.FormValue("zynr") != "作业" || r.FormValue("isDeleted") != "1" {
			t.Error("bad submission")
		}
		file, _, err := r.FormFile("fileupload")
		if err != nil {
			t.Error(err)
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil || string(data) != "demo" {
			t.Error("wrong attachment")
		}
		fmt.Fprint(w, `{"result":"success"}`)
	case "pageListXsbyWgq":
		fmt.Fprint(w, `[{"ggid":"n1","bt":"Update","sfqd":1,"fjmc":"notice.txt","ggnr":"SGVsbG8="},{"ggid":"n2","sfyd":1}]`)
	case "beforeViewXs":
		fmt.Fprint(w, `<a class="ml-10" href="/downloadFile?wjid=x"></a>`)
	case "pageList":
		switch {
		case strings.Contains(path, "kjflb"):
			fmt.Fprint(w, `[{"kjflid":"group1","bt":"Slides"}]`)
		case strings.Contains(path, "/teacher/"):
			fmt.Fprint(w, `[{"zyid":"ta","wjs":2}]`)
		default:
			fmt.Fprint(w, `[{"ywid":"rec","id":"item","ywlx":"KCKJ","bt":"Note"}]`)
		}
	case "kjxxbByWlkcidAndSizeForStudent":
		if f.failFiles.Load() {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprint(w, `[{"kjxxid":"f1","wjid":"file","bt":"Course.pdf","isNew":true,"kjflid":"group1","wjdx":4},{"kjxxid":"f2","bt":"old.txt"}]`)
	case "downloadFile":
		fmt.Fprint(w, "demo")
	case "kctlList", "kcdyList":
		fmt.Fprint(w, `[{"id":"post","bt":"Test post"}]`)
	case "bqListByWlkcid":
		fmt.Fprint(w, `[{"bqid":"board"}]`)
	case "pageListWks":
		fmt.Fprintf(w, `[{"wjid":"q1","jssj":%d},{"wjid":"q2","jssj":1},{"wjid":"q3","tjsj":1}]`, time.Now().Add(time.Hour).Unix())
	case "getWjnr":
		fmt.Fprint(w, `[{"wtid":"question","wtbt":"Choose","list":[{"xxid":"a","xxbt":"Option"}]}]`)
	case "gnt":
		fmt.Fprint(w, "registrar")
	case "add", "delete", "addZd", "delZd", "addorUpdate":
		fmt.Fprint(w, `{"result":"success"}`)
	default:
		t.Errorf("unexpected learn route %s", path)
		http.NotFound(w, r)
	}
}

func TestTrustedLogin(t *testing.T) {
	f := services(t)
	f.failure(7, model.ErrNotFound, "auth", "2fa", "status")
	challenge := f.json(4, "auth", "login", "--non-interactive")
	if !bytes.Contains(challenge, []byte("DOUBLE_AUTH_REQUIRED")) || !bytes.Contains(challenge, []byte("approaches")) {
		t.Fatal(string(challenge))
	}
	pending := decode[model.DoubleAuthChallenge](t, f.json(0, "auth", "2fa", "status"))
	if len(pending.Approaches) != 3 {
		t.Fatal(pending)
	}
	f.json(0, "auth", "2fa", "send", "--method", "mobile")
	f.json(0, "auth", "2fa", "verify", "--method", "mobile", "--code", "123456", "--trust")
	status := decode[model.AuthStatus](t, f.json(0, "auth", "status"))
	if !status.Authenticated || !status.SessionValid || !status.HasFingerPrint || !status.HasFingerGenPrint || status.HasSavedPassword || !status.HasSavedUsername || status.PendingDoubleAuth {
		t.Fatal(status)
	}
	f.json(0, "auth", "login", "--non-interactive")
	if f.checks.Load() != 1 || f.sends.Load() != 1 || f.trusts.Load() != 1 {
		t.Fatal("repeated login or code delivery")
	}
	t.Setenv("XT_CLI_PASSWORD", "")
	f.input = "synthetic-password\r\n"
	f.json(0, "auth", "login", "--password-stdin", "--non-interactive", "--force", "--save-password")
	if f.checks.Load() != 2 {
		t.Fatal("forced login skipped")
	}
	s, err := store.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := s.LoadProfileConfig("default")
	if err != nil || cfg.Password != "synthetic-password" {
		t.Fatal("stdin password not saved as requested")
	}
	f.json(0, "auth", "logout", "--clear-finger")
	status = decode[model.AuthStatus](t, f.json(0, "auth", "status", "--live"))
	if status.Authenticated || status.HasSavedPassword || status.HasFingerPrint {
		t.Fatal(status)
	}
}

func signedIn(t *testing.T) *fixture {
	f := services(t)
	f.failure(4, model.ErrDoubleAuthRequired, "auth", "login", "--non-interactive")
	f.json(0, "auth", "2fa", "verify", "--method", "mobile", "--code", "123456")
	if f.trusts.Load() != 0 {
		t.Fatal("unexpected device trust when --trust is omitted")
	}
	return f
}

func TestOverviewAndSelectors(t *testing.T) {
	f := signedIn(t)
	for _, alias := range []string{"overview", "todo"} {
		r := decode[model.OverviewReport](t, f.json(0, alias, "--course", "Data"))
		if r.CourseCount != 1 || len(r.PendingHomeworks) != 4 || len(r.UnreadNotices) != 1 || len(r.NewFiles) != 1 || len(r.OngoingQuestionnaires) != 1 || len(r.Warnings) != 0 {
			t.Fatalf("invalid overview %+v", r)
		}
		for i, want := range []string{"overdue", "critical", "soon", "upcoming"} {
			h := r.PendingHomeworks[i]
			if h.CourseID != "c1" || h.Urgency != want || h.TimeRemaining == "" {
				t.Fatal(h)
			}
		}
	}
	if f.reads.Load() != 1 {
		t.Fatal("expected cached report")
	}
	for _, flag := range []string{"--no-cache", "--cache-ttl=0"} {
		f.json(0, "overview", "--course", "Data", flag)
	}
	if f.reads.Load() != 3 {
		t.Fatal("expected fresh reads")
	}
	r := decode[model.OverviewReport](t, f.json(0, "todo", "--course", "system", "--days", "1"))
	if len(r.PendingHomeworks) != 2 || r.PendingHomeworks[0].CourseID != "c2" {
		t.Fatal("wrong course or deadline filter")
	}
	f.failure(7, model.ErrAmbiguousCourse, "files", "list", "--course", "dat")
	f.failure(7, model.ErrNotFound, "hw", "list", "--course", "missing")
	f.failFiles.Store(true)
	r = decode[model.OverviewReport](t, f.json(0, "overview"))
	if len(r.Warnings) != 2 || len(r.NewFiles) != 0 || len(r.PendingHomeworks) != 8 {
		t.Fatal("partial failures lost")
	}
	f.failFiles.Store(false)
	r = decode[model.OverviewReport](t, f.json(0, "todo"))
	if len(r.Warnings) != 0 || len(r.NewFiles) != 2 {
		t.Fatal("partial report cached")
	}
}

func TestSubmission(t *testing.T) {
	f := signedIn(t)
	dir := t.TempDir()
	file, content := filepath.Join(dir, "demo.txt"), filepath.Join(dir, "content")
	if err := os.WriteFile(file, []byte("demo"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(content, []byte("作业"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"homework", "submit", "h1", "--file", file, "--content-file", content, "--remove-attachment"}
	f.failure(2, model.ErrInvalidArgs, append(args, "--content", "duplicate", "--yes")...)
	f.failure(2, model.ErrConfirmationRequired, args...)
	p := decode[model.SubmitPreview](t, f.json(0, append(args, "--dry-run")...))
	if !p.DryRun || p.ContentPreview != "作业" || p.AttachmentBytes != 4 || p.AttachmentPath != file || !p.RemoveAttachment {
		t.Fatal(p)
	}
	f.json(0, append(args, "--yes", "--dry-run")...)
	if f.submits.Load() != 0 {
		t.Fatal("posted without confirmation")
	}
	p = decode[model.SubmitPreview](t, f.json(0, append(args, "--yes")...))
	if p.DryRun || f.submits.Load() != 1 {
		t.Fatal("confirmed submission missing")
	}
}

func TestWebCommands(t *testing.T) {
	f := signedIn(t)
	for _, tc := range []struct{ command, contains string }{
		{"user info", "Example"},
		{"semesters current", "2026-2027-1"},
		{"semesters list", "2026-2027-1"},
		{"courses list --lang en --semester 2026-2027-1", "Data Systems"},
		{"courses students 100", "2025000001"},
		{"courses sort c2 c1", "updated"},
		{"hw list --course c1 --status pending --due-within 24h", "h1"},
		{"hw list --course c1 --status graded", "h5"},
		{"hw list --role teacher --status pending", "ta"},
		{"homework show base --raw-html", "<p>Instructions</p>"},
		{"files categories Data", "Slides"},
		{"files list --course c1 --category Slides --new-only --query course", "Course.pdf"},
		{"notifications list --important-only --unread-only --include-expired", "Update"},
		{"notices show n1 --course c2", "Hello"},
		{"discussions list", "Test post"},
		{"discussions boards c1", "board"},
		{"questions list", "Test post"},
		{"questionnaires list --ongoing-only", "q1"},
		{"qnr show q1 --course c2", "Option"},
		{"favorites list --type file --course 101", "rec"},
		{"favorites add file f1", "updated"},
		{"favorites pin rec", "updated"},
		{"favorites unpin rec", "updated"},
		{"favorites remove rec", "updated"},
		{"comments list", "Note"},
		{"comments set file f1 note", "updated"},
		{"comments clear file f1", "updated"},
		{"calendar list", "Room 1"},
		{"calendar list --graduate --from 20260907 --to 20260913", "Room 1"},
	} {
		data := f.json(0, strings.Fields(tc.command)...)
		if !strings.Contains(string(data), tc.contains) {
			t.Errorf("%s missing %s in %s", tc.command, tc.contains, data)
		}
	}
	f.failure(7, model.ErrNotFound, "hw", "show", "none")
	f.failure(2, model.ErrInvalidArgs, "qnr", "show", "q1")
	f.failure(2, model.ErrInvalidArgs, "calendar", "list", "--from", "invalid")
	dir := t.TempDir()
	for i := range 2 {
		sync := decode[model.SyncResult](t, f.json(0, "files", "sync", "--course", "c1", "--category", "group1", "-o", dir))
		if sync.Downloaded != 1-i || sync.Skipped != i || sync.Failed != 0 {
			t.Fatal(sync)
		}
	}
	f.json(0, "files", "download", "file", "-o", filepath.Join(dir, "out.pdf"))
	f.json(0, "notices", "download", "n1", "-o", dir)
	f.json(0, "hw", "download", "h1", "--part", "attachment", "-o", dir)
	for _, p := range []string{"Slides/Course.pdf", "out.pdf", "notice.txt", "example.txt"} {
		data, err := os.ReadFile(filepath.Join(dir, p))
		if err != nil || string(data) != "demo" {
			t.Fatalf("download %s: %v", p, err)
		}
	}
	for _, format := range []string{"markdown", "table"} {
		out := f.run(0, "overview", "--format", format)
		if !strings.Contains(out, "pending homeworks") || !strings.Contains(out, "critical") {
			t.Fatal(out)
		}
	}
}

func TestOffline(t *testing.T) {
	f := isolated(t)
	if !json.Valid([]byte(f.run(0, "version"))) {
		t.Fatal("default output must be JSON when piped")
	}
	if !bytes.Contains(f.json(0, "version"), []byte("go_version")) {
		t.Fatal("missing build info")
	}
	md, err := skills.FS.ReadFile("xuetang-cli/SKILL.md")
	if err != nil || f.run(0, "skill", "print") != string(md) {
		t.Fatal("skill text mismatch")
	}
	bundle := decode[map[string]string](t, f.json(0, "skill", "print"))
	if bundle["skill_md"] != string(md) || bundle["commands_md"] == "" {
		t.Fatal("incomplete bundle")
	}
	dir := t.TempDir()
	f.json(0, "skill", "install", "--target", dir)
	for name, key := range map[string]string{"SKILL.md": "skill_md", "references/commands.md": "commands_md"} {
		data, err := os.ReadFile(filepath.Join(dir, "xuetang-cli", name))
		if err != nil || string(data) != bundle[key] {
			t.Errorf("bad installed %s", name)
		}
	}
	for _, shell := range []string{"bash", "fish", "zsh", "powershell"} {
		if !strings.Contains(f.run(0, "completion", shell), "xt-cli") {
			t.Fatalf("empty %s script", shell)
		}
	}
	t.Setenv("XT_CLI_FORMAT", "table")
	t.Setenv("XT_CLI_PROFILE", "test-profile")
	if !strings.Contains(f.run(0, "version"), "FIELD") {
		t.Fatal("env format ignored")
	}
	if !strings.Contains(f.run(0, "version", "--format", "markdown"), "| field |") {
		t.Fatal("flag override ignored")
	}
	if !strings.Contains(f.run(0, "version", "--json"), "test-profile") {
		t.Fatal("env profile ignored")
	}
	f.json(0, "help", "auth", "login")
	f.json(0, "auth", "--help")
	for _, bad := range []string{"version --oops", "--oops version", "unknown", "auth missing", "auth status extra", "hw show", "overview --days nope", "version --role other", "version --lang other", "files sync --course c1", "version --cache-ttl=-1s", "auth 2fa verify --code 123456", "auth 2fa send --method totp", "completion other"} {
		f.failure(2, model.ErrInvalidArgs, strings.Fields(bad)...)
	}
	f.failure(3, model.ErrAuthRequired, "auth", "login", "--non-interactive")
	f.failure(2, model.ErrInvalidArgs, "auth", "login", "--password-stdin")
	if !json.Valid([]byte(f.run(2, "version", "--oops", "--format", "json"))) {
		t.Fatal("bad JSON for unknown flag")
	}
}

func TestAutoTOTPWithoutTrust(t *testing.T) {
	f := services(t)
	t.Setenv("XT_CLI_TOTP_SECRET", "JBSWY3DPEHPK3PXP")
	f.json(0, "auth", "login", "--non-interactive", "--auto-totp", "--trust=false")
	if f.trusts.Load() != 0 {
		t.Fatal("trusted device despite opt-out")
	}
}

func TestProfileIsolationAndStreams(t *testing.T) {
	f := isolated(t)
	s, err := store.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SaveProfileConfig("default", model.ProfileConfig{Username: "2025000001", Password: "private-example", IDBaseURL: "http://127.0.0.1:1"}); err != nil {
		t.Fatal(err)
	}
	f.failure(3, model.ErrAuthRequired, "auth", "login", "--non-interactive", "--username", "2025000002")
	f.failure(2, model.ErrInvalidArgs, "hw", "submit", "h1", "--content-file=", "--yes")
	f.failure(2, model.ErrInvalidArgs, "notices", "download", "n1", "--output=")
	var out, stderr bytes.Buffer
	root := cli.NewRootCmd(cli.Streams{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &stderr})
	root.SetArgs([]string{"version"})
	if err = root.ExecuteContext(t.Context()); err != nil || !json.Valid(out.Bytes()) {
		t.Fatalf("custom streams failed: %v", err)
	}
	out.Reset()
	exit := cli.Run(t.Context(), []string{"hw", "submit", "h1", "--format", "table"}, strings.NewReader(""), &out, &stderr)
	if exit != 2 || out.Len() != 0 || !strings.Contains(stderr.String(), "--dry-run") {
		t.Fatal("human-readable confirmation hint missing")
	}
}
