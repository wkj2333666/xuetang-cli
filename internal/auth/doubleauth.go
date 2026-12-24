package auth

import (
	"context"
	"encoding/json"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

const doublePath = "/b/doubleAuth/login"

type DoubleAuthSendResult struct {
	Method      model.DoubleAuthMethod `json:"method"`
	MaskedPhone string                 `json:"masked_phone,omitempty"`
	SentAt      time.Time              `json:"sent_at"`
}

type VerifyDoubleAuthRequest struct {
	Method     model.DoubleAuthMethod
	Code       string
	Trust      bool
	DeviceName string
}

type VerifyDoubleAuthResult struct {
	LoginResult
	Trusted bool `json:"trusted"`
}

type doubleResponse struct {
	Result      string          `json:"result"`
	Msg         string          `json:"msg"`
	Object      json.RawMessage `json:"object"`
	RedirectURL string          `json:"redirectUrl"`
	Ticket      string          `json:"ticket"`
}

func (a *Authenticator) doublePost(ctx context.Context, path string, form url.Values, failure model.ErrorCode) (doubleResponse, error) {
	var resp doubleResponse
	p, err := a.request(ctx, a.idBase+path, form)
	if err != nil {
		return resp, err
	}
	if json.Unmarshal([]byte(p.body), &resp) != nil || resp.Result == "" {
		return resp, model.NewAppError(model.ErrUpstream, "invalid double authentication response")
	}
	if resp.Result != "success" {
		return resp, model.NewAppError(failure, first(resp.Msg, "double authentication failed"))
	}
	return resp, nil
}

func (a *Authenticator) challenge(ctx context.Context, req LoginRequest, fp model.FingerprintState) (*LoginResult, error) {
	resp, err := a.doublePost(ctx, doublePath, url.Values{"action": {"FIND_APPROACHES"}}, model.ErrOperationFailed)
	if err != nil {
		return nil, err
	}
	var info struct {
		Phone  string `json:"phone"`
		WeChat bool   `json:"hasWeChatBool"`
		TOTP   bool   `json:"hasTotp"`
	}
	if json.Unmarshal(resp.Object, &info) != nil {
		return nil, model.NewAppError(model.ErrUpstream, "invalid verification methods")
	}
	ch := model.DoubleAuthChallenge{MaskedPhone: info.Phone, HasWeChat: info.WeChat, HasTOTP: info.TOTP, CreatedAt: time.Now().UTC()}
	if info.WeChat {
		ch.Approaches = append(ch.Approaches, model.DoubleAuthWeChat)
	}
	if info.Phone != "" {
		ch.Approaches = append(ch.Approaches, model.DoubleAuthMobile)
	}
	if info.TOTP {
		ch.Approaches = append(ch.Approaches, model.DoubleAuthTOTP)
	}
	pending := model.PendingDoubleAuth{Challenge: ch, Username: req.Username, FingerPrint: fp.FingerPrint,
		IDBaseURL: a.idBase, LearnBaseURL: a.learnBase, Cookies: a.jar.Export()}
	if err = a.store.SavePendingDoubleAuth(a.profile, pending); err != nil {
		return nil, err
	}
	if err = a.store.ClearSession(a.profile); err != nil {
		return nil, err
	}
	if req.AutoTOTP && req.TOTPSecret != "" && info.TOTP {
		code, err := GenerateTOTP(req.TOTPSecret, time.Now())
		if err != nil {
			return nil, model.NewAppError(model.ErrInvalidArgs, err.Error())
		}
		result, err := a.verify(ctx, pending, VerifyDoubleAuthRequest{Method: model.DoubleAuthTOTP, Code: code, Trust: true, DeviceName: req.DeviceName})
		if err != nil {
			return nil, err
		}
		return &result.LoginResult, nil
	}
	return nil, challengeError(ch)
}

func challengeError(ch model.DoubleAuthChallenge) error {
	e := model.NewAppError(model.ErrDoubleAuthRequired, "second factor required")
	e.Details = ch
	e.Hint = "Use xt-cli auth 2fa send for WeChat or mobile, then xt-cli auth 2fa verify with the code. TOTP needs only the verify step."
	return e
}

func (a *Authenticator) pending() (model.PendingDoubleAuth, error) {
	p, err := a.store.LoadPendingDoubleAuth(a.profile)
	if err != nil {
		return p, err
	}
	if p.FingerPrint == "" {
		return p, model.NewAppError(model.ErrAuthRequired, "no pending verification, log in first")
	}
	a.mu.Lock()
	a.idBase = first(p.IDBaseURL, a.idBase)
	a.learnBase = first(p.LearnBaseURL, a.learnBase)
	a.token = ""
	a.mu.Unlock()
	a.jar.Import(p.Cookies)
	return p, nil
}

func (a *Authenticator) SendDoubleAuthCode(ctx context.Context, method model.DoubleAuthMethod) (*DoubleAuthSendResult, error) {
	a.flow.Lock()
	defer a.flow.Unlock()
	p, err := a.pending()
	if err != nil {
		return nil, err
	}
	if (method != model.DoubleAuthWeChat && method != model.DoubleAuthMobile) || !slices.Contains(p.Challenge.Approaches, method) {
		return nil, model.NewAppError(model.ErrInvalidArgs, "unavailable code delivery method")
	}
	_, err = a.doublePost(ctx, doublePath, url.Values{"action": {"SEND_CODE"}, "type": {string(method)}}, model.ErrOperationFailed)
	if err != nil {
		return nil, err
	}
	p.SelectedType = method
	p.CodeSentAt = time.Now().UTC()
	p.Cookies = a.jar.Export()
	if err = a.store.SavePendingDoubleAuth(a.profile, p); err != nil {
		return nil, err
	}
	return &DoubleAuthSendResult{Method: method, MaskedPhone: p.Challenge.MaskedPhone, SentAt: p.CodeSentAt}, nil
}

func (a *Authenticator) VerifyDoubleAuth(ctx context.Context, req VerifyDoubleAuthRequest) (*VerifyDoubleAuthResult, error) {
	a.flow.Lock()
	defer a.flow.Unlock()
	p, err := a.pending()
	if err != nil {
		return nil, err
	}
	return a.verify(ctx, p, req)
}

func (a *Authenticator) verify(ctx context.Context, p model.PendingDoubleAuth, req VerifyDoubleAuthRequest) (*VerifyDoubleAuthResult, error) {
	if req.Method == "" {
		req.Method = p.SelectedType
	}
	if !slices.Contains(p.Challenge.Approaches, req.Method) || strings.TrimSpace(req.Code) == "" {
		return nil, model.NewAppError(model.ErrInvalidArgs, "an available verification method and code are required")
	}
	fp, err := a.store.LoadFingerprints(a.profile)
	if err != nil {
		return nil, err
	}
	if fp.FingerPrint != "" && fp.FingerPrint != p.FingerPrint {
		return nil, model.NewAppError(model.ErrAuthRequired, "device fingerprint changed, log in again")
	}
	fp.FingerPrint = p.FingerPrint
	// VERITY is the spelling used by the ID service.
	action := "VERITY_CODE"
	if req.Method == model.DoubleAuthTOTP {
		action = "VERITY_TOTP_CODE"
	}
	resp, err := a.doublePost(ctx, doublePath, url.Values{"action": {action}, "vericode": {req.Code}}, model.ErrBadCredential)
	if err != nil {
		// A rejected code may still rotate the ID service's session cookie.
		p.Cookies = a.jar.Export()
		if saveErr := a.store.SavePendingDoubleAuth(a.profile, p); saveErr != nil {
			return nil, saveErr
		}
		return nil, err
	}
	if req.Trust {
		name := first(req.DeviceName, "xt-cli/"+runtime.GOOS)
		saved, err := a.doublePost(ctx, "/b/doubleAuth/personal/saveFinger", url.Values{
			"fingerprint": {fp.FingerPrint}, "deviceName": {name}, "radioVal": {"是"}, "singleLogin": {"yes"},
		}, model.ErrOperationFailed)
		if err != nil {
			return nil, err
		}
		var browserFP string
		if json.Unmarshal(saved.Object, &browserFP) != nil || browserFP == "" {
			return nil, model.NewAppError(model.ErrUpstream, "missing trusted device fingerprint")
		}
		fp.FingerGenPrint = browserFP
		fp.TrustedAt = time.Now().UTC()
		fp.DeviceName = name
		if err = a.store.SaveFingerprints(a.profile, fp); err != nil {
			return nil, err
		}
	}
	login, err := a.resume(ctx, resp, fp)
	if err != nil {
		return nil, err
	}
	return &VerifyDoubleAuthResult{LoginResult: *login, Trusted: req.Trust}, nil
}

func (a *Authenticator) resume(ctx context.Context, resp doubleResponse, fp model.FingerprintState) (*LoginResult, error) {
	var object string
	if json.Unmarshal(resp.Object, &object) != nil {
		var nested doubleResponse
		if json.Unmarshal(resp.Object, &nested) == nil {
			resp.RedirectURL = first(resp.RedirectURL, nested.RedirectURL)
			resp.Ticket = first(resp.Ticket, nested.Ticket)
		}
	}
	if resp.Ticket != "" {
		return a.finish(ctx, resp.Ticket)
	}
	target := first(resp.RedirectURL, object)
	if target == "" {
		target = a.idBase + entryPath
	}
	if strings.HasPrefix(target, "ticket=") {
		target = "?" + target
	}
	u, err := url.Parse(target)
	if err != nil {
		return nil, model.NewAppError(model.ErrUpstream, "invalid verification redirect")
	}
	if ticket := u.Query().Get("ticket"); ticket != "" {
		return a.finish(ctx, ticket)
	}
	if resp.RedirectURL == "" && !strings.ContainsAny(target, "/:?") {
		return a.finish(ctx, target)
	}
	base, err := url.Parse(a.idBase)
	if err != nil {
		return nil, model.NewAppError(model.ErrInvalidArgs, "invalid ID URL")
	}
	u = base.ResolveReference(u)
	if !sameOrigin(u, a.idBase) && !sameOrigin(u, a.learnBase) {
		return nil, model.NewAppError(model.ErrUpstream, "unexpected verification redirect origin")
	}
	p, err := a.request(ctx, u.String(), nil)
	if err != nil {
		return nil, err
	}
	return a.processLogin(ctx, p, fp, nil)
}

func sameOrigin(u *url.URL, base string) bool {
	origin, err := url.Parse(base)
	return err == nil && u.Scheme == origin.Scheme && strings.EqualFold(u.Host, origin.Host)
}
