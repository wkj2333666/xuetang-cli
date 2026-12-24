// Package cli implements the xt-cli command line and its process exit codes.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/wkj2333666/xuetang-cli/internal/auth"
	"github.com/wkj2333666/xuetang-cli/internal/client"
	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/store"
)

var _ client.SessionProvider = (*auth.Authenticator)(nil)

type app struct {
	root                                  *cobra.Command
	json, raw, noCache                    bool
	format, profile, semester, role, lang string
	idURL, learnURL, registrarURL         string
	ttl                                   time.Duration
	store                                 *store.Store
	auth                                  *auth.Authenticator
	api                                   *client.Client
	cfg                                   model.ProfileConfig
}

func Execute(ctx context.Context) int {
	return Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
}

func Run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	a := &app{}
	root := a.command(stdin, stdout, stderr)
	root.SetArgs(append([]string{}, args...))
	if err := root.ExecuteContext(ctx); err != nil {
		var e *model.AppError
		if !errors.As(err, &e) {
			e = invalid(err.Error())
		}
		// Cobra can fail before parsing the output flags.
		if a.format == "json" || a.json || wantsJSON(args) {
			_ = writeJSON(stdout, model.Envelope{Error: e})
		} else {
			_, _ = fmt.Fprintf(stderr, "%s: %s\n", e.Code, e.Message)
			if e.Hint != "" {
				_, _ = fmt.Fprintln(stderr, e.Hint)
			}
			if e.Details != nil {
				_ = render(stderr, a.format, e.Details)
			}
		}
		return e.ExitCode
	}
	return model.ExitOK
}

func wantsJSON(args []string) bool {
	for i, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--json" || arg == "--json=true" || arg == "--format=json" || arg == "--format" && i+1 < len(args) && args[i+1] == "json" {
			return true
		}
	}
	return false
}

type Streams struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// NewRootCmd constructs an independent command tree with optional injected streams.
func NewRootCmd(streams ...Streams) *cobra.Command {
	if len(streams) > 0 {
		s := streams[0]
		return (&app{}).command(s.Stdin, s.Stdout, s.Stderr)
	}
	return (&app{}).command(os.Stdin, os.Stdout, os.Stderr)
}

func showHelp(cmd *cobra.Command, _ []string) error { return cmd.Help() }

func (a *app) command(in io.Reader, out, errOut io.Writer) *cobra.Command {
	root := &cobra.Command{Use: "xt-cli", Short: "Access Tsinghua Web Learning", SilenceErrors: true, SilenceUsage: true, Args: cobra.NoArgs}
	root.SetIn(in)
	root.SetOut(out)
	root.SetErr(errOut)
	a.root = root
	root.RunE = showHelp
	help := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if a.explicitJSON() {
			_ = writeJSON(cmd.OutOrStdout(), model.Envelope{OK: true, Data: map[string]string{"help": cmd.UsageString()}})
			return
		}
		help(cmd, args)
	})
	root.SetHelpCommand(&cobra.Command{Use: "help [command ...]", Short: "Display command help", RunE: func(cmd *cobra.Command, args []string) error {
		target, rest, err := root.Find(args)
		if err != nil || len(rest) != 0 {
			return invalid("unknown help topic")
		}
		target.InitDefaultHelpFlag()
		return target.Help()
	}})
	format := "json"
	if terminal(out) {
		format = "table"
	}
	f := root.PersistentFlags()
	f.BoolVar(&a.json, "json", false, "Return a JSON envelope")
	f.StringVar(&a.format, "format", first(os.Getenv("XT_CLI_FORMAT"), format), "Output format (json, table, markdown)")
	f.StringVar(&a.profile, "profile", first(os.Getenv("XT_CLI_PROFILE"), store.DefaultProfile), "Account profile")
	f.StringVar(&a.semester, "semester", "", "Semester ID (default current)")
	f.StringVar(&a.role, "role", "student", "Course role (student, teacher)")
	f.StringVar(&a.lang, "lang", "", "Web Learning language (zh, en)")
	f.BoolVar(&a.noCache, "no-cache", false, "Bypass the read cache")
	f.DurationVar(&a.ttl, "cache-ttl", 2*time.Minute, "Overview cache lifetime (0 disables)")
	f.BoolVar(&a.raw, "raw-html", false, "Include untrusted HTML")
	f.StringVar(&a.idURL, "id-base-url", "", "Identity service URL")
	f.StringVar(&a.learnURL, "learn-base-url", "", "Web Learning URL")
	f.StringVar(&a.registrarURL, "registrar-base-url", "", "Registrar URL")
	a.authentication()
	a.overview()
	a.courses()
	a.homework()
	a.materials()
	a.community()
	a.personal()
	a.offline()
	a.updateCommand()
	return root
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func invalid(msg string) *model.AppError { return model.NewAppError(model.ErrInvalidArgs, msg) }
func missing(what string) *model.AppError {
	return model.NewAppError(model.ErrNotFound, what+" not found")
}

func operationError(err error) *model.AppError {
	var e *model.AppError
	if errors.As(err, &e) {
		return e
	}
	e = model.NewAppError(model.ErrOperationFailed, "command failed")
	var path *os.PathError
	if errors.As(err, &path) {
		e.Message = path.Error()
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		e.Message = err.Error()
	}
	e.Cause = err
	return e
}

func group(parent *cobra.Command, name, short string, aliases ...string) *cobra.Command {
	c := &cobra.Command{Use: name, Short: short, Aliases: aliases, Args: cobra.NoArgs, RunE: showHelp}
	parent.AddCommand(c)
	return c
}

type action func(context.Context, []string) (any, error)

func (a *app) add(parent *cobra.Command, use, short string, run action) *cobra.Command {
	c := &cobra.Command{Use: use, Short: short, Args: cobra.ExactArgs(strings.Count(use, "<"))}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		if a.json {
			a.format = "json"
		}
		if !slices.Contains([]string{"table", "markdown", "json"}, a.format) {
			return invalid("expected --format json, table or markdown")
		}
		if a.role != "student" && a.role != "teacher" {
			return invalid("expected --role student or teacher")
		}
		if a.lang != "" && a.lang != "zh" && a.lang != "en" {
			return invalid("expected --lang zh or en")
		}
		if a.ttl < 0 {
			return invalid("--cache-ttl cannot be negative")
		}
		for _, name := range []string{"course", "output", "file", "content-file", "profile"} {
			if cmd.Flags().Changed(name) {
				value, _ := cmd.Flags().GetString(name)
				if strings.TrimSpace(value) == "" {
					return invalid("--" + name + " must not be empty")
				}
			}
		}
		ctx := cmd.Context()
		if parent.Name() != "skill" && cmd.Name() != "version" && cmd.Name() != "completion" && cmd.Name() != "update" {
			if err := a.setup(ctx, parent.Name() != "auth" && parent.Name() != "2fa" && cmd.Name() != "submit"); err != nil {
				return operationError(err)
			}
		}
		data, err := run(ctx, args)
		if err != nil {
			return operationError(err)
		}
		// Shell scripts and skill text can be written directly by the handler.
		if data == nil {
			return nil
		}
		if a.format == "json" {
			err = writeJSON(cmd.OutOrStdout(), model.Envelope{OK: true, Data: data, Meta: map[string]any{"profile": a.profile, "command": cmd.CommandPath()}})
		} else {
			err = render(cmd.OutOrStdout(), a.format, data)
		}
		if err != nil {
			return operationError(err)
		}
		return nil
	}
	parent.AddCommand(c)
	return c
}

func (a *app) setup(ctx context.Context, applyLanguage bool) error {
	var err error
	a.store, err = store.NewStore()
	if err != nil {
		return err
	}
	a.cfg, err = a.store.LoadProfileConfig(a.profile)
	if err != nil {
		return err
	}
	a.learnURL = first(a.learnURL, a.cfg.LearnBaseURL)
	a.auth = auth.New(a.store, auth.Options{Profile: a.profile, IDBaseURL: a.idURL, LearnBaseURL: a.learnURL})
	a.api = client.New(a.auth, client.Options{LearnBaseURL: a.learnURL, RegistrarBaseURL: first(a.registrarURL, a.cfg.RegistrarURL), IncludeRawHTML: a.raw})
	if applyLanguage && a.lang != "" {
		return a.api.SetLanguage(ctx, model.Language(a.lang))
	}
	return nil
}

func (a *app) courseRole() model.CourseType { return model.CourseType(a.role) }

func (a *app) changed(err error) (any, error) {
	if err != nil {
		return nil, err
	}
	_ = a.store.CacheClear(a.profile)
	return map[string]bool{"updated": true}, nil
}
