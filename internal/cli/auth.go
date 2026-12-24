package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/auth"
	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func (a *app) authentication() {
	g := group(a.root, "auth", "Manage sessions and device trust")
	var live, all, clear bool
	status := a.add(g, "status", "Check saved credentials and session validity", func(ctx context.Context, _ []string) (any, error) {
		// Status only contacts Web Learning when a session is present and --live is true.
		return a.auth.Status(ctx, live)
	})
	status.Flags().BoolVar(&live, "live", true, "Validate an existing session online (use --live=false for offline check)")
	var opts loginOptions
	login := a.add(g, "login", "Sign in with credentials or a saved session", func(ctx context.Context, _ []string) (any, error) { return a.login(ctx, opts) })
	f := login.Flags()
	f.StringVar(&opts.req.Username, "username", "", "Account ID")
	f.StringVar(&opts.req.FingerPrint, "finger-print", "", "Import device fingerprint")
	f.StringVar(&opts.req.FingerGenPrint, "finger-gen-print", "", "Import trusted browser fingerprint")
	f.BoolVar(&opts.stdin, "password-stdin", false, "Read password from standard input")
	f.BoolVar(&opts.batch, "non-interactive", false, "Never prompt for credentials")
	f.BoolVar(&opts.save, "save-password", false, "Save password in the local profile")
	f.BoolVar(&opts.force, "force", false, "Start a new login even with a valid session")
	f.BoolVar(&opts.req.AutoTOTP, "auto-totp", false, "Use a configured authenticator secret")
	f.BoolVar(&opts.trust, "trust", true, "Remember device after automatic verification")

	two := group(g, "2fa", "Resume a login challenge")
	a.add(two, "status", "Show available verification methods", func(context.Context, []string) (any, error) {
		p, err := a.store.LoadPendingDoubleAuth(a.profile)
		if err != nil {
			return nil, err
		}
		if p.FingerPrint == "" {
			return nil, missing("pending verification")
		}
		return p.Challenge, nil
	})
	var method string
	send := a.add(two, "send", "Request a verification code", func(ctx context.Context, _ []string) (any, error) {
		if method != "mobile" && method != "wechat" {
			return nil, invalid("expected --method mobile or wechat")
		}
		return a.auth.SendDoubleAuthCode(ctx, model.DoubleAuthMethod(method))
	})
	send.Flags().StringVar(&method, "method", "", "Delivery method (mobile, wechat)")
	var req auth.VerifyDoubleAuthRequest
	verify := a.add(two, "verify", "Complete verification", func(ctx context.Context, _ []string) (any, error) {
		if method != "mobile" && method != "wechat" && method != "totp" || strings.TrimSpace(req.Code) == "" {
			return nil, invalid("provide --method mobile, wechat or totp and --code")
		}
		req.Method = model.DoubleAuthMethod(method)
		result, err := a.auth.VerifyDoubleAuth(ctx, req)
		if err == nil {
			err = a.afterLogin(ctx, &result.LoginResult)
		}
		return result, err
	})
	verify.Flags().StringVar(&method, "method", "", "Verification method (mobile, wechat, totp)")
	verify.Flags().StringVar(&req.Code, "code", "", "Verification code")
	verify.Flags().BoolVar(&req.Trust, "trust", false, "Remember this device for future logins")
	verify.Flags().StringVar(&req.DeviceName, "device-name", "", "Trusted device label")
	logout := a.add(g, "logout", "Remove local session and pending verification", func(ctx context.Context, _ []string) (any, error) {
		return map[string]bool{"authenticated": false}, a.auth.Logout(ctx, all, clear)
	})
	logout.Flags().BoolVar(&all, "all", true, "Also forget saved credentials and cache")
	logout.Flags().BoolVar(&clear, "clear-finger", false, "Remove device fingerprints")
}

type loginOptions struct {
	req                              auth.LoginRequest
	stdin, batch, save, force, trust bool
}

func (a *app) login(ctx context.Context, o loginOptions) (any, error) {
	r := o.req
	r.Username, r.Password, r.TOTPSecret = a.auth.ResolveCredentials(r)
	// A username override must not reuse another account's stored secrets.
	if a.cfg.Username != "" && r.Username != a.cfg.Username {
		r.Password = os.Getenv("XT_CLI_PASSWORD")
		r.TOTPSecret = os.Getenv("XT_CLI_TOTP_SECRET")
		if r.TOTPSecret == "" {
			r.AutoTOTP = false
		}
	}
	if !o.force && !o.save && !o.stdin && r.FingerPrint == "" && r.FingerGenPrint == "" && (r.Username == "" || r.Username == a.cfg.Username) {
		status, err := a.auth.Status(ctx, true)
		if err != nil {
			return nil, err
		}
		if status.SessionValid {
			if a.lang != "" {
				err = a.api.SetLanguage(ctx, model.Language(a.lang))
				status.Language = a.auth.Language()
			}
			return status, err
		}
	}
	in, out := a.root.InOrStdin(), a.root.ErrOrStderr()
	prompt := !o.batch && !a.explicitJSON() && terminal(in)
	reader := bufio.NewReader(in)
	if prompt && r.Username == "" {
		fmt.Fprint(out, "Account ID: ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, invalid("could not read account ID")
		}
		r.Username = strings.TrimSpace(line)
	}
	if o.stdin || prompt && r.Password == "" {
		if terminal(in) {
			restore, err := hideEcho(in.(*os.File))
			if err != nil {
				return nil, invalid("cannot disable terminal echo, pipe a password using --password-stdin")
			}
			defer restore()
			if prompt {
				fmt.Fprint(out, "Password: ")
			}
			line, err := reader.ReadString('\n')
			restore()
			if prompt {
				fmt.Fprintln(out)
			}
			if err != nil {
				return nil, invalid("could not read password")
			}
			r.Password = strings.TrimRight(line, "\r\n")
		} else {
			data, err := io.ReadAll(reader)
			if err != nil {
				return nil, invalid("could not read password")
			}
			r.Password = strings.TrimRight(string(data), "\r\n")
		}
		if r.Password == "" {
			return nil, invalid("empty password")
		}
	}
	if r.Username == "" || r.Password == "" {
		return nil, model.NewAppError(model.ErrAuthRequired, "login requires a username and password")
	}
	// The built-in automatic verification always trusts the device. For
	// --trust=false, resume the challenge explicitly instead.
	manual := r.AutoTOTP && !o.trust && r.TOTPSecret != ""
	if manual {
		r.AutoTOTP = false
	}
	result, err := a.auth.Login(ctx, r)
	var e *model.AppError
	if err != nil && (!errors.As(err, &e) || e.Code != model.ErrDoubleAuthRequired) {
		return nil, err
	}
	cfg := a.cfg
	if cfg.Username != r.Username {
		cfg.Password = ""
		cfg.TOTPSecret = ""
	}
	cfg.Username = r.Username
	if o.save {
		cfg.Password = r.Password
	}
	if cfg != a.cfg {
		if saveErr := a.store.SaveProfileConfig(a.profile, cfg); saveErr != nil {
			return nil, saveErr
		}
	}
	if err != nil && manual {
		if ch, ok := e.Details.(model.DoubleAuthChallenge); ok && ch.HasTOTP {
			code, codeErr := auth.GenerateTOTP(r.TOTPSecret, time.Now())
			if codeErr != nil {
				return nil, invalid("invalid authenticator secret")
			}
			verified, verifyErr := a.auth.VerifyDoubleAuth(ctx, auth.VerifyDoubleAuthRequest{Method: model.DoubleAuthTOTP, Code: code})
			if verifyErr != nil {
				return nil, verifyErr
			}
			result, err = &verified.LoginResult, nil
		}
	}
	if err == nil {
		err = a.afterLogin(ctx, result)
	}
	return result, err
}

func (a *app) afterLogin(ctx context.Context, r *auth.LoginResult) error {
	if err := a.store.CacheClear(a.profile); err != nil {
		return err
	}
	if a.lang != "" {
		if err := a.api.SetLanguage(ctx, model.Language(a.lang)); err != nil {
			return err
		}
		r.Language = a.auth.Language()
	}
	return nil
}
