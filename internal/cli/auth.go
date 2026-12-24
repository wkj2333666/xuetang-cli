package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/wkj2333666/xuetang-cli/internal/auth"
	"github.com/wkj2333666/xuetang-cli/internal/model"
)

// isInteractiveInput reports whether an input stream supports interactive prompts.
// Overridden in tests to exercise the interactive wizard without a PTY.
var isInteractiveInput = terminal

func (a *app) authentication() {
	g := group(a.root, "auth", "Manage sessions and device trust")
	var live, all, clear bool
	status := a.add(g, "status", "Check saved credentials and session validity", func(ctx context.Context, _ []string) (any, error) {
		// Status only contacts Web Learning when a session is present and --live is true.
		return a.auth.Status(ctx, live)
	})
	status.Flags().BoolVar(&live, "live", true, "Validate an existing session online (use --live=false for offline check)")

	var opts loginOptions
	var loginCmd *cobra.Command
	loginCmd = a.add(g, "login", "Sign in with credentials or a saved session", func(ctx context.Context, _ []string) (any, error) {
		opts.trustSet = loginCmd.Flags().Changed("trust")
		opts.saveSet = loginCmd.Flags().Changed("save-password")
		return a.login(ctx, opts)
	})
	f := loginCmd.Flags()
	f.StringVar(&opts.req.Username, "username", "", "Account ID")
	f.StringVar(&opts.req.FingerPrint, "finger-print", "", "Import device fingerprint")
	f.StringVar(&opts.req.FingerGenPrint, "finger-gen-print", "", "Import trusted browser fingerprint")
	f.BoolVar(&opts.stdin, "password-stdin", false, "Read password from standard input")
	f.BoolVar(&opts.batch, "non-interactive", false, "Never prompt for credentials or 2FA")
	f.BoolVar(&opts.save, "save-password", false, "Save password in the local profile")
	f.BoolVar(&opts.force, "force", false, "Start a new login even with a valid session")
	f.BoolVar(&opts.req.AutoTOTP, "auto-totp", false, "Use a configured authenticator secret")
	f.BoolVar(&opts.trust, "trust", true, "Remember device after interactive or automatic verification")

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
	var verifyCmd *cobra.Command
	verifyCmd = a.add(two, "verify", "Complete verification", func(ctx context.Context, _ []string) (any, error) {
		return a.verify2FA(ctx, method, req, verifyCmd.Flags().Changed("trust"))
	})
	verifyCmd.Flags().StringVar(&method, "method", "", "Verification method (mobile, wechat, totp)")
	verifyCmd.Flags().StringVar(&req.Code, "code", "", "Verification code")
	verifyCmd.Flags().BoolVar(&req.Trust, "trust", false, "Remember this device for future logins")
	verifyCmd.Flags().StringVar(&req.DeviceName, "device-name", "", "Trusted device label")

	logout := a.add(g, "logout", "Remove local session and pending verification", func(ctx context.Context, _ []string) (any, error) {
		return map[string]bool{"authenticated": false}, a.auth.Logout(ctx, all, clear)
	})
	logout.Flags().BoolVar(&all, "all", true, "Also forget saved credentials and cache")
	logout.Flags().BoolVar(&clear, "clear-finger", false, "Remove device fingerprints")
}

type loginOptions struct {
	req                                                 auth.LoginRequest
	stdin, batch, save, saveSet, force, trust, trustSet bool
}

func (a *app) login(ctx context.Context, o loginOptions) (any, error) {
	explicitUser := o.req.Username != "" || os.Getenv("XT_CLI_USERNAME") != ""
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
	interactive := !o.batch && !a.explicitJSON() && isInteractiveInput(in)
	reader := bufio.NewReader(in)
	if interactive && !explicitUser {
		if r.Username != "" {
			_, _ = fmt.Fprintf(out, "Account ID [%s]: ", r.Username)
		} else {
			_, _ = fmt.Fprint(out, "Account ID: ")
		}
		line, err := readPromptLine(reader)
		if err != nil {
			return nil, invalid("could not read account ID")
		}
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			if trimmed != r.Username {
				r.Password = os.Getenv("XT_CLI_PASSWORD")
				r.TOTPSecret = os.Getenv("XT_CLI_TOTP_SECRET")
			}
			r.Username = trimmed
		}
	}
	if o.stdin || (interactive && r.Password == "") {
		switch {
		case terminal(in):
			restore, err := hideEcho(in.(*os.File))
			if err != nil {
				return nil, invalid("cannot disable terminal echo, pipe a password using --password-stdin")
			}
			defer restore()
			if interactive {
				_, _ = fmt.Fprint(out, "Password: ")
			}
			line, err := readPromptLine(reader)
			restore()
			if interactive {
				_, _ = fmt.Fprintln(out)
			}
			if err != nil {
				return nil, invalid("could not read password")
			}
			r.Password = strings.TrimRight(line, "\r\n")
		case o.stdin:
			data, err := io.ReadAll(reader)
			if err != nil {
				return nil, invalid("could not read password")
			}
			r.Password = strings.TrimRight(string(data), "\r\n")
		default:
			_, _ = fmt.Fprint(out, "Password: ")
			line, err := readPromptLine(reader)
			if err != nil {
				return nil, invalid("could not read password")
			}
			r.Password = strings.TrimRight(line, "\r\n")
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
	if err != nil && interactive {
		if ch, ok := e.Details.(model.DoubleAuthChallenge); ok {
			verified, verifyErr := a.interactive2FA(ctx, reader, out, ch, "", o.trust, o.trustSet)
			if verifyErr != nil {
				return nil, verifyErr
			}
			if saveErr := a.maybePromptSavePassword(reader, out, &cfg, r.Password, interactive, o.saveSet); saveErr != nil {
				return nil, saveErr
			}
			if afterErr := a.afterLogin(ctx, &verified.LoginResult); afterErr != nil {
				return nil, afterErr
			}
			return verified, nil
		}
	}
	if err == nil {
		if saveErr := a.maybePromptSavePassword(reader, out, &cfg, r.Password, interactive, o.saveSet); saveErr != nil {
			return nil, saveErr
		}
		err = a.afterLogin(ctx, result)
	}
	return result, err
}

func (a *app) maybePromptSavePassword(reader *bufio.Reader, out io.Writer, cfg *model.ProfileConfig, password string, interactive, saveSet bool) error {
	if !interactive || saveSet || password == "" || cfg.Password == password {
		return nil
	}
	_, _ = fmt.Fprintln(out, "Web Learning sessions expire after ~1 hour.")
	_, _ = fmt.Fprint(out, "Save password locally (mode 0600) for automatic re-login? [y/N]: ")
	line, err := readPromptLine(reader)
	if err != nil {
		// Treat EOF as declining optional password persistence after a successful login.
		if errors.Is(err, io.EOF) {
			return nil
		}
		return invalid("could not read password save preference")
	}
	ans := strings.ToLower(strings.TrimSpace(line))
	if ans == "y" || ans == "yes" {
		cfg.Password = password
		if err := a.store.SaveProfileConfig(a.profile, *cfg); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, "Password saved locally for automatic re-login.")
	}
	return nil
}

func (a *app) verify2FA(ctx context.Context, method string, req auth.VerifyDoubleAuthRequest, trustSet bool) (any, error) {
	in, out := a.root.InOrStdin(), a.root.ErrOrStderr()
	interactive := !a.explicitJSON() && isInteractiveInput(in)

	if interactive && (method == "" || strings.TrimSpace(req.Code) == "") {
		p, err := a.store.LoadPendingDoubleAuth(a.profile)
		if err != nil {
			return nil, err
		}
		if p.FingerPrint == "" {
			return nil, missing("pending verification")
		}
		reader := bufio.NewReader(in)
		selected := model.DoubleAuthMethod(method)
		if selected == "" {
			selected = p.SelectedType
		}
		verified, err := a.interactive2FA(ctx, reader, out, p.Challenge, selected, req.Trust, trustSet)
		if err != nil {
			return nil, err
		}
		if err := a.afterLogin(ctx, &verified.LoginResult); err != nil {
			return nil, err
		}
		return verified, nil
	}

	if method != "mobile" && method != "wechat" && method != "totp" || strings.TrimSpace(req.Code) == "" {
		return nil, invalid("provide --method mobile, wechat or totp and --code")
	}
	req.Method = model.DoubleAuthMethod(method)
	result, err := a.auth.VerifyDoubleAuth(ctx, req)
	if err == nil {
		err = a.afterLogin(ctx, &result.LoginResult)
	}
	return result, err
}

func (a *app) interactive2FA(
	ctx context.Context,
	reader *bufio.Reader,
	out io.Writer,
	ch model.DoubleAuthChallenge,
	alreadySent model.DoubleAuthMethod,
	trustFlag bool,
	trustSet bool,
) (*auth.VerifyDoubleAuthResult, error) {
	if len(ch.Approaches) == 0 {
		return nil, model.NewAppError(model.ErrOperationFailed, "no two-factor authentication methods available")
	}
	method := alreadySent
	if method == "" {
		if len(ch.Approaches) == 1 {
			method = ch.Approaches[0]
			_, _ = fmt.Fprintf(out, "Two-factor authentication required. Using %s.\n", formatApproach(method, ch.MaskedPhone))
		} else {
			_, _ = fmt.Fprintln(out, "Two-factor authentication required. Choose a verification method:")
			for i, m := range ch.Approaches {
				_, _ = fmt.Fprintf(out, "  %d) %s\n", i+1, formatApproach(m, ch.MaskedPhone))
			}
			_, _ = fmt.Fprint(out, "Select method [1]: ")
			line, err := readPromptLine(reader)
			if err != nil {
				return nil, invalid("could not read verification method")
			}
			chosen, err := parseApproachChoice(strings.TrimSpace(line), ch.Approaches)
			if err != nil {
				return nil, err
			}
			method = chosen
		}
	}

	if (method == model.DoubleAuthMobile || method == model.DoubleAuthWeChat) && alreadySent != method {
		if _, err := a.auth.SendDoubleAuthCode(ctx, method); err != nil {
			return nil, err
		}
		_, _ = fmt.Fprintf(out, "Verification code sent via %s.\n", formatApproach(method, ch.MaskedPhone))
	}

	trust := trustFlag
	trustAsked := trustSet

	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if method == model.DoubleAuthTOTP {
			_, _ = fmt.Fprint(out, "Verification code (6 digits): ")
		} else {
			_, _ = fmt.Fprint(out, "Verification code (6 digits, or 'r' to resend): ")
		}
		line, err := readPromptLine(reader)
		if err != nil {
			return nil, invalid("could not read verification code")
		}
		code := strings.TrimSpace(line)
		if (code == "r" || code == "resend") && (method == model.DoubleAuthMobile || method == model.DoubleAuthWeChat) {
			if _, err := a.auth.SendDoubleAuthCode(ctx, method); err != nil {
				return nil, err
			}
			_, _ = fmt.Fprintf(out, "Verification code resent via %s.\n", formatApproach(method, ch.MaskedPhone))
			attempt--
			continue
		}
		if code == "" {
			if attempt < maxAttempts {
				_, _ = fmt.Fprintln(out, "Code cannot be empty, please try again.")
				continue
			}
			return nil, invalid("empty verification code")
		}
		if !trustAsked {
			_, _ = fmt.Fprint(out, "Trust this device for future logins? [Y/n]: ")
			tline, err := readPromptLine(reader)
			if err != nil {
				return nil, invalid("could not read device trust preference")
			}
			ans := strings.ToLower(strings.TrimSpace(tline))
			trust = ans == "" || ans == "y" || ans == "yes"
			trustAsked = true
		}
		verified, err := a.auth.VerifyDoubleAuth(ctx, auth.VerifyDoubleAuthRequest{
			Method: method,
			Code:   code,
			Trust:  trust,
		})
		if err == nil {
			return verified, nil
		}
		var appErr *model.AppError
		if errors.As(err, &appErr) && appErr.Code == model.ErrBadCredential && attempt < maxAttempts {
			_, _ = fmt.Fprintf(out, "Verification failed (%s). Please try again (%d/%d).\n", appErr.Message, attempt, maxAttempts)
			continue
		}
		return nil, err
	}
	return nil, model.NewAppError(model.ErrBadCredential, "verification failed")
}

func formatApproach(m model.DoubleAuthMethod, maskedPhone string) string {
	switch m {
	case model.DoubleAuthWeChat:
		return "WeChat (wechat)"
	case model.DoubleAuthMobile:
		if maskedPhone != "" {
			return fmt.Sprintf("Mobile SMS (%s)", maskedPhone)
		}
		return "Mobile SMS (mobile)"
	case model.DoubleAuthTOTP:
		return "Authenticator TOTP (totp)"
	default:
		return string(m)
	}
}

func parseApproachChoice(input string, approaches []model.DoubleAuthMethod) (model.DoubleAuthMethod, error) {
	if input == "" {
		return approaches[0], nil
	}
	if n, err := strconv.Atoi(input); err == nil && n >= 1 && n <= len(approaches) {
		return approaches[n-1], nil
	}
	lower := strings.ToLower(input)
	for _, m := range approaches {
		if string(m) == lower {
			return m, nil
		}
	}
	return "", invalid(fmt.Sprintf("invalid selection %q", input))
}

func readPromptLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", err
	}
	return line, nil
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
