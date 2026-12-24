package auth

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emmansun/gmsm/sm2"
	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/store"
)

const (
	username   = "2025000001"
	password   = "example-password"
	deviceFP   = "00112233445566778899aabbccddeeff"
	browserFP  = "example-browser-fp"
	ticketLink = `<a href="/continue?other=123&amp;ticket=sample%2Bticket&amp;next=test">continue</a>`
)

type fixture struct {
	s                       *store.Store
	opts                    Options
	checks, singles, trusts atomic.Int32
	expired                 atomic.Bool
}

func (f *fixture) auth() *Authenticator { return New(f.s, f.opts) }

func requireCode(t *testing.T, err error, code model.ErrorCode) *model.AppError {
	t.Helper()
	var app *model.AppError
	if !errors.As(err, &app) || app.Code != code || app.ExitCode != model.ExitCodeFor(code) {
		t.Fatalf("want %s, got %v", code, err)
	}
	return app
}

func mockLogin(t *testing.T, mode string) *fixture {
	t.Helper()
	for _, key := range []string{"XT_CLI_USERNAME", "XT_CLI_PASSWORD", "XT_CLI_TOTP_SECRET"} {
		t.Setenv(key, "")
	}
	f := &fixture{s: store.NewStoreWithDirs(t.TempDir(), t.TempDir(), t.TempDir())}
	priv, key := keyPair(t)
	learn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case roamingPath:
			if r.URL.Query().Get("ticket") != "sample+ticket" {
				t.Errorf("invalid ticket %v", r.URL.Query())
			}
			http.SetCookie(w, &http.Cookie{Name: "learn", Value: "session", Path: "/"})
			f.expired.Store(false)
		case indexPath:
			if cookie, err := r.Cookie("learn"); err != nil || cookie.Value != "session" || f.expired.Load() {
				http.Error(w, "expired", http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `<script src="/f/wlxt/common/languagejs?lang=en"></script><a href="?n=1&amp;_csrf=csrf-token">link</a>`)
		default:
			t.Errorf("unexpected Learn path %s", r.URL.Path)
		}
	}))
	t.Cleanup(learn.Close)
	id := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "xt-cli/1.0" {
			t.Error("missing user agent")
		}
		if r.URL.Path != entryPath && r.URL.Path != "/continue" {
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
				t.Errorf("wrong method or content type for %s", r.URL.Path)
			}
			if err := r.ParseForm(); err != nil {
				t.Error(err)
				return
			}
		}
		field := func(name, want string) {
			if !r.PostForm.Has(name) || r.PostForm.Get(name) != want {
				t.Errorf("missing or wrong field %s on %s", name, r.URL.Path)
			}
		}
		cookie := func(name, value string) {
			if c, err := r.Cookie(name); err != nil || c.Value != value {
				t.Errorf("missing cookie %s on %s", name, r.URL.Path)
			}
		}
		set := func(value string) {
			http.SetCookie(w, &http.Cookie{Name: "id", Value: value, Path: "/", HttpOnly: true})
		}
		switch r.URL.Path {
		case entryPath:
			if mode == "captcha" {
				fmt.Fprint(w, `$("#c_code").removeClass('hidden');`)
				return
			}
			if c, err := r.Cookie("id"); mode == "single" || err == nil && c.Value == "verified" {
				fmt.Fprint(w, `<form action="/do/off/ui/auth/login/checkSingle"></form>`)
				return
			}
			set("form")
			fmt.Fprintf(w, `<script>function checkSingle(){}</script><input id="sm2publicKey" value="%s">`, key)
		case loginPath + "check":
			f.checks.Add(1)
			cookie("id", "form")
			field("i_user", username)
			field("singleLogin", "on")
			field("i_captcha", "")
			field("fingerPrint", deviceFP)
			browser := ""
			if mode == "password" || f.trusts.Load() > 0 {
				browser = browserFP
			}
			field("fingerGenPrint", browser)
			field("fingerGenPrint3", browser)
			b, err := hex.DecodeString(r.PostForm.Get("i_pass"))
			if err != nil {
				t.Error(err)
				return
			}
			plain, err := sm2.Decrypt(priv, b)
			if err != nil || string(plain) != password {
				t.Error("incorrect encrypted password")
			}
			switch mode {
			case "bad":
				fmt.Fprint(w, strings.Repeat(`$("#c_note").show();`, 4))
				return
			case "manual", "auto", "redirect", "untrusted":
				if f.trusts.Load() == 0 {
					set("challenge")
					fmt.Fprint(w, "二次认证")
					return
				}
			}
			fmt.Fprint(w, ticketLink)
		case loginPath + "checkSingle":
			f.singles.Add(1)
			field("i_rememberme", "on")
			field("fingerPrint", deviceFP)
			field("fingerGenPrint", browserFP)
			fmt.Fprint(w, ticketLink)
		case doublePath:
			switch r.PostForm.Get("action") {
			case "FIND_APPROACHES":
				cookie("id", "challenge")
				set("methods")
				fmt.Fprint(w, `{"result":"success","object":{"phone":"***0000","hasWeChatBool":true,"hasTotp":true}}`)
			case "SEND_CODE":
				cookie("id", "methods")
				field("type", "mobile")
				set("sent")
				fmt.Fprint(w, `{"result":"success"}`)
			case "VERITY_CODE":
				if r.PostForm.Get("vericode") != "123456" {
					cookie("id", "sent")
					set("retry")
					fmt.Fprint(w, `{"result":"error","msg":"wrong code"}`)
					return
				}
				cookie("id", "retry")
				set("verified")
				switch mode {
				case "redirect":
					fmt.Fprint(w, `{"result":"success","redirectUrl":"/continue"}`)
				case "untrusted":
					fmt.Fprint(w, `{"result":"success","object":"sample+ticket"}`)
				default:
					fmt.Fprint(w, `{"result":"success"}`)
				}
			case "VERITY_TOTP_CODE":
				cookie("id", "methods")
				now := time.Now()
				code, _ := GenerateTOTP(testSecret, now)
				prev, _ := GenerateTOTP(testSecret, now.Add(-30*time.Second))
				if got := r.PostForm.Get("vericode"); got != code && got != prev {
					t.Error("bad automatic TOTP")
				}
				set("verified")
				fmt.Fprint(w, `{"result":"success","object":"/continue?ticket=sample%2Bticket"}`)
			default:
				t.Errorf("unexpected verification action %s", r.PostForm.Get("action"))
			}
		case "/continue":
			cookie("id", "verified")
			fmt.Fprint(w, ticketLink)
		case "/b/doubleAuth/personal/saveFinger":
			cookie("id", "verified")
			field("fingerprint", deviceFP)
			field("singleLogin", "yes")
			field("radioVal", "是")
			if mode == "auto" {
				field("deviceName", "xt-cli/"+runtime.GOOS)
			} else {
				field("deviceName", "example-device")
			}
			f.trusts.Add(1)
			fmt.Fprintf(w, `{"result":"success","object":%q}`, browserFP)
		default:
			t.Errorf("unexpected ID path %s", r.URL.Path)
		}
	}))
	t.Cleanup(id.Close)
	f.opts = Options{IDBaseURL: id.URL, LearnBaseURL: learn.URL}
	must(t, f.s.SaveProfileConfig("", model.ProfileConfig{Username: username, Password: password}))
	fp := model.FingerprintState{FingerPrint: deviceFP}
	if mode == "single" || mode == "password" {
		fp.FingerGenPrint = browserFP
	}
	must(t, f.s.SaveFingerprints("", fp))
	return f
}

func TestLoginAndRefresh(t *testing.T) {
	f := mockLogin(t, "password")
	ctx := t.Context()
	a := f.auth()
	result, err := a.Login(ctx, LoginRequest{})
	must(t, err)
	if !result.Authenticated || a.CSRFToken() != "csrf-token" || a.Language() != model.LanguageEN {
		t.Fatal(result)
	}
	b := f.auth()
	must(t, b.EnsureSession(ctx))
	if b.CSRFToken() != "csrf-token" || f.checks.Load() != 1 {
		t.Fatal("session was not reused")
	}
	status, err := b.Status(ctx, true)
	must(t, err)
	if !status.SessionValid || !status.HasSavedUsername || !status.HasSavedPassword {
		t.Fatal(status)
	}
	f.expired.Store(true)
	c := f.auth()
	must(t, c.EnsureSession(ctx))
	if f.checks.Load() != 2 {
		t.Fatal("did not refresh expired session")
	}
	must(t, c.RefreshSession(ctx))
	if f.checks.Load() != 3 {
		t.Fatal("did not force login")
	}
	c.SetLanguage(model.LanguageZH)
	must(t, c.PersistSession())
	state, err := f.s.LoadSession("")
	must(t, err)
	if state.Language != model.LanguageZH {
		t.Fatal("language not persisted")
	}
	must(t, c.Logout(ctx, false, false))
	status, err = c.Status(ctx, false)
	must(t, err)
	if status.Authenticated || !status.HasFingerPrint || !status.HasFingerGenPrint || c.CSRFToken() != "" || len(c.jar.Export()) != 0 {
		t.Fatal(status)
	}
	must(t, c.Logout(ctx, true, true))
	status, err = c.Status(ctx, false)
	must(t, err)
	if status.HasFingerPrint || status.HasFingerGenPrint || status.HasSavedPassword {
		t.Fatal(status)
	}
}

func TestSingleLogin(t *testing.T) {
	f := mockLogin(t, "single")
	_, err := f.auth().Login(t.Context(), LoginRequest{})
	must(t, err)
	if f.singles.Load() != 1 || f.checks.Load() != 0 {
		t.Fatal("wrong login branch")
	}
}

func TestManualVerification(t *testing.T) {
	for _, mode := range []string{"manual", "redirect", "untrusted"} {
		t.Run(mode, func(t *testing.T) {
			f := mockLogin(t, mode)
			ctx := t.Context()
			_, err := f.auth().Login(ctx, LoginRequest{TOTPSecret: testSecret})
			app := requireCode(t, err, model.ErrDoubleAuthRequired)
			ch := app.Details.(model.DoubleAuthChallenge)
			if !reflect.DeepEqual(ch.Approaches, []model.DoubleAuthMethod{"wechat", "mobile", "totp"}) || !strings.Contains(app.Hint, "xt-cli auth 2fa send") || !strings.Contains(app.Hint, "xt-cli auth 2fa verify") {
				t.Fatal(app)
			}
			pending, err := f.s.LoadPendingDoubleAuth("")
			must(t, err)
			fp, err := f.s.LoadFingerprints("")
			must(t, err)
			if pending.FingerPrint != deviceFP || fp.FingerPrint != deviceFP || pending.Username != username || pending.IDBaseURL != f.opts.IDBaseURL {
				t.Fatal("incomplete pending state")
			}
			// The next two CLI invocations recover both endpoints and cookies from disk.
			sent, err := New(f.s, Options{}).SendDoubleAuthCode(ctx, model.DoubleAuthMobile)
			must(t, err)
			if sent.SentAt.IsZero() || sent.Method != model.DoubleAuthMobile {
				t.Fatal(sent)
			}
			requireCode(t, f.auth().EnsureSession(ctx), model.ErrDoubleAuthRequired)
			if f.checks.Load() != 1 {
				t.Fatal("session check restarted pending login")
			}
			_, err = New(f.s, Options{}).VerifyDoubleAuth(ctx, VerifyDoubleAuthRequest{Code: "000000"})
			if requireCode(t, err, model.ErrBadCredential).Message != "wrong code" {
				t.Fatal(err)
			}
			a := New(f.s, Options{})
			trust := mode != "untrusted"
			result, err := a.VerifyDoubleAuth(ctx, VerifyDoubleAuthRequest{Code: "123456", Trust: trust, DeviceName: "example-device"})
			must(t, err)
			if !result.Authenticated || result.Trusted != trust || a.CSRFToken() != "csrf-token" {
				t.Fatal(result)
			}
			status, err := a.Status(ctx, true)
			must(t, err)
			if !status.SessionValid || status.PendingDoubleAuth || status.HasFingerGenPrint != trust {
				t.Fatal(status)
			}
			fp, err = f.s.LoadFingerprints("")
			must(t, err)
			if trust {
				if fp.FingerGenPrint != browserFP || fp.TrustedAt.IsZero() || fp.DeviceName != "example-device" {
					t.Fatal(fp)
				}
				_, err = f.auth().Login(ctx, LoginRequest{})
				must(t, err)
				if f.checks.Load() != 2 {
					t.Fatal("expected follow-up password login")
				}
			} else if f.trusts.Load() != 0 {
				t.Fatal("unexpected device trust")
			}
			if mode == "manual" && f.singles.Load() != 1 {
				t.Fatal("missing checkSingle after verification")
			}
		})
	}
}

func TestAutoTOTP(t *testing.T) {
	f := mockLogin(t, "auto")
	t.Setenv("XT_CLI_TOTP_SECRET", testSecret)
	a := f.auth()
	_, err := a.Login(t.Context(), LoginRequest{AutoTOTP: true})
	must(t, err)
	status, err := a.Status(t.Context(), true)
	must(t, err)
	if !status.SessionValid || status.PendingDoubleAuth || status.TrustedAt == nil || f.trusts.Load() != 1 {
		t.Fatal(status)
	}
}

func TestLoginFailures(t *testing.T) {
	for mode, code := range map[string]model.ErrorCode{"bad": model.ErrBadCredential, "captcha": model.ErrCaptchaRequired} {
		t.Run(mode, func(t *testing.T) {
			f := mockLogin(t, mode)
			_, err := f.auth().Login(t.Context(), LoginRequest{})
			requireCode(t, err, code)
			if mode == "captcha" && f.checks.Load() != 0 {
				t.Fatal("submitted credentials despite captcha")
			}
		})
	}
}

func TestCredentialsAndFingerprints(t *testing.T) {
	s := store.NewStoreWithDirs(t.TempDir(), t.TempDir(), t.TempDir())
	must(t, s.SaveProfileConfig("", model.ProfileConfig{Username: "saved", Password: "saved-password", TOTPSecret: testSecret}))
	t.Setenv("XT_CLI_USERNAME", "env")
	t.Setenv("XT_CLI_PASSWORD", "env-password")
	t.Setenv("XT_CLI_TOTP_SECRET", "")
	a := New(s, Options{})
	u, p, secret := a.ResolveCredentials(LoginRequest{Username: username})
	if u != username || p != "env-password" || secret != testSecret {
		t.Fatal("credential precedence")
	}
	fp, err := a.EnsureFingerprints("", "", "")
	must(t, err)
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(fp.FingerPrint) {
		t.Fatal("bad generated fingerprint")
	}
	same, err := New(s, Options{}).EnsureFingerprints("", "", "")
	must(t, err)
	if fp != same {
		t.Fatal("fingerprint changed")
	}
	_, err = a.EnsureFingerprints("", deviceFP, browserFP)
	must(t, err)
	got, err := s.LoadFingerprints("")
	must(t, err)
	if got.FingerPrint != deviceFP || got.FingerGenPrint != browserFP {
		t.Fatal("overrides not persisted")
	}
}

func TestMissingCredentialsAndPendingState(t *testing.T) {
	f := mockLogin(t, "manual")
	ctx := t.Context()
	must(t, f.s.SaveProfileConfig("", model.ProfileConfig{}))
	a := f.auth()
	requireCode(t, a.EnsureSession(ctx), model.ErrAuthRequired)
	_, err := a.SendDoubleAuthCode(ctx, model.DoubleAuthWeChat)
	requireCode(t, err, model.ErrAuthRequired)
	_, err = a.VerifyDoubleAuth(ctx, VerifyDoubleAuthRequest{Method: model.DoubleAuthTOTP, Code: "123456"})
	requireCode(t, err, model.ErrAuthRequired)
	_, err = a.Login(ctx, LoginRequest{Username: username, Password: password})
	requireCode(t, err, model.ErrDoubleAuthRequired)
	_, err = a.SendDoubleAuthCode(ctx, model.DoubleAuthTOTP)
	requireCode(t, err, model.ErrInvalidArgs)
	must(t, a.Logout(ctx, false, false))
	status, err := a.Status(ctx, false)
	must(t, err)
	if status.PendingDoubleAuth || !status.HasFingerPrint {
		t.Fatal(status)
	}
}
