package cli

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/emmansun/gmsm/sm2"
	"github.com/wkj2333666/xuetang-cli/internal/store"
)

func setupInteractiveMock(t *testing.T) (args []string, sends, trusts, checks *atomic.Int32) {
	t.Helper()
	for _, key := range []string{"CONFIG", "STATE", "CACHE"} {
		t.Setenv("XT_CLI_"+key+"_DIR", t.TempDir())
	}
	for _, key := range []string{"USERNAME", "PASSWORD", "TOTP_SECRET", "FORMAT", "PROFILE"} {
		t.Setenv("XT_CLI_"+key, "")
	}
	priv, err := sm2.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubHex := fmt.Sprintf("04%064x%064x", priv.X, priv.Y)
	sends, trusts, checks = new(atomic.Int32), new(atomic.Int32), new(atomic.Int32)
	var fpVal atomic.Value

	idSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/login/form/"):
			fmt.Fprintf(w, `<input id="sm2publicKey" value="%s">`, pubHex)
		case strings.HasSuffix(r.URL.Path, "/login/check"):
			fp := r.FormValue("fingerPrint")
			if checks.Add(1) == 1 {
				fpVal.Store(fp)
				http.SetCookie(w, &http.Cookie{Name: "pending", Value: "yes", Path: "/"})
				fmt.Fprint(w, "二次认证")
				return
			}
			if fp != fpVal.Load() || r.FormValue("fingerGenPrint") != "trusted-fp" || r.FormValue("fingerGenPrint3") != "trusted-fp" {
				t.Errorf("expected trusted dual fingerprints, got fp=%q gen=%q gen3=%q", fp, r.FormValue("fingerGenPrint"), r.FormValue("fingerGenPrint3"))
			}
			fmt.Fprint(w, `<a href="?ticket=ok-ticket">continue</a>`)
		case r.URL.Path == "/b/doubleAuth/login":
			switch r.FormValue("action") {
			case "FIND_APPROACHES":
				fmt.Fprint(w, `{"result":"success","object":{"phone":"19*******00","hasWeChatBool":true,"hasTotp":false}}`)
			case "SEND_CODE":
				sends.Add(1)
				fmt.Fprint(w, `{"result":"success"}`)
			case "VERITY_CODE":
				if r.FormValue("vericode") != "654321" {
					fmt.Fprint(w, `{"result":"error","msg":"invalid code"}`)
					return
				}
				fmt.Fprint(w, `{"result":"success","ticket":"ok-ticket"}`)
			default:
				t.Errorf("unexpected action %s", r.FormValue("action"))
			}
		case strings.HasSuffix(r.URL.Path, "/saveFinger"):
			trusts.Add(1)
			fmt.Fprint(w, `{"result":"success","object":"trusted-fp"}`)
		default:
			t.Errorf("unexpected id path %s", r.URL.Path)
		}
	}))
	learnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "roaming_entry") {
			http.SetCookie(w, &http.Cookie{Name: "learn", Value: "ok", Path: "/"})
			return
		}
		if r.URL.Path == "/f/wlxt/index/course/student/" {
			fmt.Fprint(w, `<a class="user-log" href="?_csrf=tok123">Student</a>`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(idSrv.Close)
	t.Cleanup(learnSrv.Close)
	return []string{"--id-base-url", idSrv.URL, "--learn-base-url", learnSrv.URL}, sends, trusts, checks
}

func TestInteractiveLoginWizardWith2FAAndTrust(t *testing.T) {
	orig := isInteractiveInput
	isInteractiveInput = func(any) bool { return true }
	t.Cleanup(func() { isInteractiveInput = orig })

	baseArgs, sends, trusts, checks := setupInteractiveMock(t)

	// Input sequence:
	// 1. Account ID
	// 2. Password
	// 3. Choose method 2 (mobile)
	// 4. First code (wrong -> retry)
	// 5. Trust prompt (empty -> default Yes)
	// 6. Second code (correct)
	// 7. Save password prompt ("y" -> save locally for auto re-login)
	input := strings.Join([]string{
		"2025000001",
		"synthetic-pass",
		"2",
		"000000",
		"",
		"654321",
		"y",
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), append(baseArgs, "auth", "login", "--format", "table"), strings.NewReader(input), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("interactive login exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if sends.Load() != 1 || trusts.Load() != 1 {
		t.Fatalf("want sends=1 trusts=1, got sends=%d trusts=%d", sends.Load(), trusts.Load())
	}
	if !strings.Contains(stderr.String(), "Choose a verification method") ||
		!strings.Contains(stderr.String(), "Trust this device") ||
		!strings.Contains(stderr.String(), "Save password locally") {
		t.Fatalf("missing interactive prompts in stderr: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "trusted") {
		t.Fatalf("expected trusted field in output: %s", stdout.String())
	}

	s, err := store.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := s.LoadProfileConfig("default")
	if err != nil || cfg.Password != "synthetic-pass" {
		t.Fatalf("expected saved password for auto re-login, got %+v err=%v", cfg, err)
	}

	// Verify subsequent forced login reuses saved password + trusted dual fingerprints without env vars or 2FA.
	stdout.Reset()
	stderr.Reset()
	code = Run(t.Context(), append(baseArgs, "auth", "login", "--force", "--non-interactive", "--json"), strings.NewReader(""), &stdout, &stderr)
	if code != 0 || checks.Load() != 2 {
		t.Fatalf("re-login failed: exit=%d checks=%d stdout=%s stderr=%s", code, checks.Load(), stdout.String(), stderr.String())
	}
}

func TestInteractiveLoginDeclineTrustAndNonInteractiveJSON(t *testing.T) {
	orig := isInteractiveInput
	isInteractiveInput = func(any) bool { return true }
	t.Cleanup(func() { isInteractiveInput = orig })

	baseArgs, sends, trusts, _ := setupInteractiveMock(t)

	// Non-interactive / --json must NEVER prompt even when stdin is a TTY.
	t.Setenv("XT_CLI_USERNAME", "2025000001")
	t.Setenv("XT_CLI_PASSWORD", "synthetic-pass")
	var stdout, stderr bytes.Buffer
	code := Run(t.Context(), append(baseArgs, "auth", "login", "--json"), strings.NewReader(""), &stdout, &stderr)
	if code != 4 || stderr.Len() != 0 {
		t.Fatalf("--json should return exit 4 without prompts, got exit=%d stderr=%s stdout=%s", code, stderr.String(), stdout.String())
	}

	// Interactive resume via `auth 2fa verify` without flags, declining trust ("n").
	stdout.Reset()
	stderr.Reset()
	input := "mobile\n654321\nn\n"
	code = Run(t.Context(), append(baseArgs, "auth", "2fa", "verify", "--format", "table"), strings.NewReader(input), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("interactive 2fa verify failed: exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if sends.Load() != 1 || trusts.Load() != 0 {
		t.Fatalf("want sends=1 trusts=0 when declined, got sends=%d trusts=%d", sends.Load(), trusts.Load())
	}
}
