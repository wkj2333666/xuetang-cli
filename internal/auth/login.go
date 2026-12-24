package auth

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/wkj2333666/xuetang-cli/internal/model"
)

const (
	loginPath   = "/do/off/ui/auth/login/"
	entryPath   = loginPath + "form/bb5df85216504820be7bba2b0ae1535b/0"
	roamingPath = "/f/j_spring_security_thauth_roaming_entry"
	indexPath   = "/f/wlxt/index/course/student/"
)

var (
	csrfPattern    = regexp.MustCompile(`[?&]_csrf=([^"&'\s<>]+)`)
	langPattern    = regexp.MustCompile(`/f/wlxt/common/languagejs\?lang=(zh|en)["']`)
	captchaPattern = regexp.MustCompile(`\$\(["']#c_code["']\)\.removeClass\(["']hidden["']\)`)
)

func networkError(err error) error {
	e := model.NewAppError(model.ErrNetwork, "authentication request failed")
	e.Retryable = true
	// URLs can contain single-use tickets.
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	e.Cause = err
	return e
}

type page struct {
	body string
	url  *url.URL
}

func (a *Authenticator) request(ctx context.Context, endpoint string, form url.Values) (page, error) {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return page{}, model.NewAppError(model.ErrInvalidArgs, "invalid authentication URL")
	}
	req.Header.Set("User-Agent", a.userAgent)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return page{}, networkError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return page{}, model.NewAppError(model.ErrAuthRequired, "session expired")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return page{}, model.NewAppError(model.ErrUpstream, fmt.Sprintf("authentication service returned HTTP %d", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return page{}, networkError(err)
	}
	return page{string(data), resp.Request.URL}, nil
}

func (a *Authenticator) FetchCSRFToken(ctx context.Context) (string, model.Language, error) {
	a.mu.RLock()
	base := a.learnBase
	a.mu.RUnlock()
	p, err := a.request(ctx, base+indexPath, nil)
	if err != nil {
		return "", "", err
	}
	match := csrfPattern.FindStringSubmatch(html.UnescapeString(p.body))
	if match == nil {
		return "", "", model.NewAppError(model.ErrAuthRequired, "Web Learning session missing or expired")
	}
	lang := a.Language()
	if m := langPattern.FindStringSubmatch(p.body); m != nil {
		lang = model.Language(m[1])
	}
	return match[1], lang, nil
}

func (a *Authenticator) Login(ctx context.Context, req LoginRequest) (*LoginResult, error) {
	a.flow.Lock()
	defer a.flow.Unlock()
	return a.login(ctx, req)
}

func (a *Authenticator) login(ctx context.Context, req LoginRequest) (*LoginResult, error) {
	cfg, err := a.store.LoadProfileConfig(a.profile)
	if err != nil {
		return nil, err
	}
	req.Username, req.Password, req.TOTPSecret = credentials(req, cfg)
	fp, err := a.EnsureFingerprints(a.profile, req.FingerPrint, req.FingerGenPrint)
	if err != nil {
		return nil, err
	}
	a.setSession("", "")
	p, err := a.request(ctx, a.idBase+entryPath, nil)
	if err != nil {
		return nil, err
	}
	return a.processLogin(ctx, p, fp, &req)
}

func checkLoginError(body string) error {
	if captchaPattern.MatchString(body) {
		return model.NewAppError(model.ErrCaptchaRequired, "ID login requires a captcha")
	}
	if strings.Count(body, `$("#c_note").show();`) > 3 {
		return model.NewAppError(model.ErrBadCredential, "invalid username or password")
	}
	return nil
}

// A nil request resumes an authenticated ID session after verification. It
// must never send a second password or recursively start another challenge.
func (a *Authenticator) processLogin(ctx context.Context, p page, fp model.FingerprintState, req *LoginRequest) (*LoginResult, error) {
	if err := checkLoginError(p.body); err != nil {
		return nil, err
	}
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(p.body))
	if err != nil {
		return nil, err
	}
	form := url.Values{"fingerPrint": {fp.FingerPrint}, "fingerGenPrint": {fp.FingerGenPrint}}
	key := doc.Find("#sm2publicKey").First()
	// Shared scripts may mention checkSingle even on the password form.
	single := doc.Find(`form[action*="checkSingle"]`).Length() > 0 ||
		(key.Length() == 0 && strings.Contains(p.body, "checkSingle"))
	switch {
	case single:
		form.Set("i_rememberme", "on")
		p, err = a.request(ctx, a.idBase+loginPath+"checkSingle", form)
	case key.Length() != 0:
		if req == nil || req.Username == "" || req.Password == "" {
			return nil, model.NewAppError(model.ErrAuthRequired, "login requires a username and password")
		}
		encrypted, e := EncryptPassword(req.Password, key.AttrOr("value", key.Text()))
		if e != nil {
			return nil, model.NewAppError(model.ErrUpstream, "invalid SM2 login key")
		}
		form.Set("i_user", req.Username)
		form.Set("i_pass", encrypted)
		form.Set("singleLogin", "on")
		form.Set("fingerGenPrint3", fp.FingerGenPrint)
		form.Set("i_captcha", "")
		p, err = a.request(ctx, a.idBase+loginPath+"check", form)
	}
	if err != nil {
		return nil, err
	}
	if strings.Contains(p.body, "二次认证") {
		if req == nil {
			return nil, model.NewAppError(model.ErrOperationFailed, "ID login still requires verification")
		}
		return a.challenge(ctx, *req, fp)
	}
	if err = checkLoginError(p.body); err != nil {
		return nil, err
	}
	return a.finishPage(ctx, p)
}

func (a *Authenticator) finishPage(ctx context.Context, p page) (*LoginResult, error) {
	// The HTTP client may already have consumed a redirect to Web Learning.
	learn, err := url.Parse(a.learnBase)
	if err != nil {
		return nil, model.NewAppError(model.ErrInvalidArgs, "invalid Web Learning URL")
	}
	if p.url.Host == learn.Host && (strings.HasSuffix(p.url.Path, roamingPath) || strings.HasSuffix(p.url.Path, indexPath)) {
		return a.finish(ctx, "")
	}
	ticket := p.url.Query().Get("ticket")
	if ticket == "" {
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(p.body))
		if err != nil {
			return nil, err
		}
		href := doc.Find("a[href]").First().AttrOr("href", "")
		if u, err := url.Parse(href); err == nil {
			ticket = u.Query().Get("ticket")
		}
		if ticket == "" {
			_, ticket, _ = strings.Cut(href, "=")
		}
	}
	if ticket == "" {
		return nil, model.NewAppError(model.ErrUpstream, "ID login did not return a roaming ticket")
	}
	return a.finish(ctx, ticket)
}

func (a *Authenticator) finish(ctx context.Context, ticket string) (*LoginResult, error) {
	if ticket != "" {
		if _, err := a.request(ctx, a.learnBase+roamingPath+"?ticket="+url.QueryEscape(ticket), nil); err != nil {
			return nil, err
		}
	}
	token, lang, err := a.FetchCSRFToken(ctx)
	if err != nil {
		return nil, err
	}
	a.setSession(token, lang)
	if err = a.persist(); err != nil {
		return nil, err
	}
	if err = a.store.ClearPendingDoubleAuth(a.profile); err != nil {
		return nil, err
	}
	return &LoginResult{Profile: a.profile, Authenticated: true, Language: lang}, nil
}
