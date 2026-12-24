// Package auth manages the ID login and Web Learning session for one profile.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/store"
)

const (
	DefaultIDBaseURL    = "https://id.tsinghua.edu.cn"
	DefaultLearnBaseURL = "https://learn.tsinghua.edu.cn"
)

type Options struct {
	Profile, IDBaseURL, LearnBaseURL string
	HTTPClient                       *http.Client
	UserAgent                        string
}

type LoginRequest struct {
	Username, Password, TOTPSecret string
	FingerPrint, FingerGenPrint    string
	AutoTOTP                       bool
	DeviceName                     string
}

type LoginResult struct {
	Profile       string         `json:"profile"`
	Authenticated bool           `json:"authenticated"`
	Language      model.Language `json:"language"`
}

type Authenticator struct {
	store                                 *store.Store
	profile, idBase, learnBase, userAgent string
	jar                                   *PersistJar
	client                                *http.Client
	// Serialize complete login transitions separately from token reads.
	flow  sync.Mutex
	mu    sync.RWMutex
	token string
	lang  model.Language
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func New(s *store.Store, opts Options) *Authenticator {
	jar := NewPersistJar()
	client := &http.Client{Timeout: 30 * time.Second, Jar: jar}
	if c := opts.HTTPClient; c != nil {
		client.Transport = c.Transport
		client.CheckRedirect = c.CheckRedirect
		if c.Timeout != 0 {
			client.Timeout = c.Timeout
		}
	}
	profile := first(opts.Profile, store.DefaultProfile)
	cfg, _ := s.LoadProfileConfig(profile)
	return &Authenticator{store: s, profile: profile,
		idBase:    strings.TrimRight(first(opts.IDBaseURL, cfg.IDBaseURL, DefaultIDBaseURL), "/"),
		learnBase: strings.TrimRight(first(opts.LearnBaseURL, cfg.LearnBaseURL, DefaultLearnBaseURL), "/"),
		userAgent: first(opts.UserAgent, "xt-cli/1.0"), client: client, jar: jar,
		lang: model.Language(first(string(cfg.DefaultLang), string(model.LanguageZH)))}
}

func (a *Authenticator) HTTPClient() *http.Client { return a.client }
func (a *Authenticator) CSRFToken() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.token
}

func (a *Authenticator) Language() model.Language {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lang
}

func (a *Authenticator) SetLanguage(lang model.Language) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.lang = lang
}

func (a *Authenticator) setSession(token string, lang model.Language) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token = token
	if lang != "" {
		a.lang = lang
	}
}

func (a *Authenticator) ResolveCredentials(req LoginRequest) (username, password, totpSecret string) {
	cfg, _ := a.store.LoadProfileConfig(a.profile)
	return credentials(req, cfg)
}

func credentials(req LoginRequest, cfg model.ProfileConfig) (string, string, string) {
	return first(req.Username, os.Getenv("XT_CLI_USERNAME"), cfg.Username),
		first(req.Password, os.Getenv("XT_CLI_PASSWORD"), cfg.Password),
		first(req.TOTPSecret, os.Getenv("XT_CLI_TOTP_SECRET"), cfg.TOTPSecret)
}

func (a *Authenticator) EnsureFingerprints(profile, overrideFP, overrideGenFP string) (model.FingerprintState, error) {
	profile = first(profile, a.profile)
	fp, err := a.store.LoadFingerprints(profile)
	if err != nil {
		return fp, err
	}
	if overrideFP != "" || overrideGenFP != "" {
		fp.FingerPrint = first(overrideFP, fp.FingerPrint)
		fp.FingerGenPrint = first(overrideGenFP, fp.FingerGenPrint)
		if fp.FingerPrint != "" {
			return fp, a.store.SaveFingerprints(profile, fp)
		}
	} else if fp.FingerPrint != "" {
		return fp, nil
	}

	var b [16]byte
	if _, err = rand.Read(b[:]); err != nil {
		return fp, err
	}
	fp.FingerPrint = hex.EncodeToString(b[:])
	existing, err := a.store.InitFingerprints(profile, fp)
	if err != nil {
		return existing, err
	}
	if existing.FingerPrint != "" && overrideGenFP == "" {
		return existing, nil
	}
	fp.FingerPrint = first(existing.FingerPrint, fp.FingerPrint)
	return fp, a.store.SaveFingerprints(profile, fp)
}

func (a *Authenticator) PersistSession() error {
	a.flow.Lock()
	defer a.flow.Unlock()
	return a.persist()
}

func (a *Authenticator) persist() error {
	return a.store.SaveSession(a.profile, model.SessionState{
		CSRFToken: a.CSRFToken(), Language: a.Language(), Cookies: a.jar.Export(), UpdatedAt: time.Now().UTC()})
}

func (a *Authenticator) EnsureSession(ctx context.Context) error {
	a.flow.Lock()
	defer a.flow.Unlock()
	if a.CSRFToken() != "" {
		return nil
	}
	// A new login would invalidate an outstanding code from another command.
	pending, err := a.store.LoadPendingDoubleAuth(a.profile)
	if err != nil {
		return err
	}
	if pending.FingerPrint != "" {
		return challengeError(pending.Challenge)
	}
	session, err := a.store.LoadSession(a.profile)
	if err != nil {
		return err
	}
	a.jar.Import(session.Cookies)
	if session.CSRFToken != "" {
		token, lang, err := a.FetchCSRFToken(ctx)
		if err == nil {
			a.setSession(token, lang)
			return a.persist()
		}
		if !authRequired(err) {
			return err
		}
	}
	return a.refresh(ctx)
}

func authRequired(err error) bool {
	var app *model.AppError
	return errors.As(err, &app) && app.Code == model.ErrAuthRequired
}

func (a *Authenticator) RefreshSession(ctx context.Context) error {
	a.flow.Lock()
	defer a.flow.Unlock()
	if a.CSRFToken() == "" {
		session, err := a.store.LoadSession(a.profile)
		if err != nil {
			return err
		}
		a.jar.Import(session.Cookies)
	}
	return a.refresh(ctx)
}

func (a *Authenticator) refresh(ctx context.Context) error {
	if len(a.jar.Export()) == 0 {
		cfg, err := a.store.LoadProfileConfig(a.profile)
		if err != nil {
			return err
		}
		user, pass, _ := credentials(LoginRequest{}, cfg)
		if user == "" || pass == "" {
			return model.NewAppError(model.ErrAuthRequired, "login requires a username and password")
		}
	}
	_, err := a.login(ctx, LoginRequest{AutoTOTP: true})
	return err
}

func (a *Authenticator) Status(ctx context.Context, verifyLive bool) (*model.AuthStatus, error) {
	a.flow.Lock()
	defer a.flow.Unlock()
	cfg, err := a.store.LoadProfileConfig(a.profile)
	if err != nil {
		return nil, err
	}
	fp, err := a.store.LoadFingerprints(a.profile)
	if err != nil {
		return nil, err
	}
	pending, err := a.store.LoadPendingDoubleAuth(a.profile)
	if err != nil {
		return nil, err
	}
	session, err := a.store.LoadSession(a.profile)
	if err != nil {
		return nil, err
	}
	status := &model.AuthStatus{
		Profile: a.profile, Authenticated: session.CSRFToken != "", Language: session.Language,
		HasFingerPrint: fp.FingerPrint != "", HasFingerGenPrint: fp.FingerGenPrint != "",
		PendingDoubleAuth: pending.FingerPrint != "", HasSavedUsername: cfg.Username != "", HasSavedPassword: cfg.Password != ""}
	if !fp.TrustedAt.IsZero() {
		status.TrustedAt = &fp.TrustedAt
	}
	if verifyLive && status.Authenticated {
		if a.CSRFToken() == "" {
			a.jar.Import(session.Cookies)
		}
		token, lang, err := a.FetchCSRFToken(ctx)
		switch {
		case authRequired(err):
			a.setSession("", "")
			status.Authenticated = false
		case err != nil:
			return nil, err
		default:
			a.setSession(token, lang)
			status.SessionValid = true
			status.Language = lang
			if err = a.persist(); err != nil {
				return nil, err
			}
		}
	}
	return status, nil
}

// Logout always removes local sessions and pending challenges. With all set,
// also forget saved credentials and cache data for this profile.
func (a *Authenticator) Logout(ctx context.Context, all, clearFinger bool) error {
	a.flow.Lock()
	defer a.flow.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	a.jar.Import(nil)
	a.setSession("", "")
	s, p := a.store, a.profile
	err := errors.Join(s.ClearSession(p), s.ClearPendingDoubleAuth(p))
	if clearFinger {
		err = errors.Join(err, s.ClearFingerprints(p))
	}
	if all {
		cfg, e := s.LoadProfileConfig(p)
		if e == nil {
			cfg.Username, cfg.Password, cfg.TOTPSecret = "", "", ""
			e = s.SaveProfileConfig(p, cfg)
		}
		err = errors.Join(err, e, s.CacheClear(p))
	}
	return err
}
