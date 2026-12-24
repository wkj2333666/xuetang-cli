// Package client implements the Web Learning and registrar APIs.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/PuerkitoBio/goquery"
	"github.com/wkj2333666/xuetang-cli/internal/model"
)

// SessionProvider supplies a shared cookie jar and Web Learning credentials.
type SessionProvider interface {
	HTTPClient() *http.Client
	CSRFToken() string
	Language() model.Language
	SetLanguage(lang model.Language)
	EnsureSession(ctx context.Context) error
	RefreshSession(ctx context.Context) error
	PersistSession() error
}

type Options struct {
	LearnBaseURL     string
	RegistrarBaseURL string
	PreviewFirstPage *bool // nil selects first-page previews
	MaxConcurrency   int
	IncludeRawHTML   bool
}

type Client struct {
	session SessionProvider
	opts    Options
	mu      sync.Mutex // serialize token renewal and language changes
}

// New uses the university servers and six workers by default.
func New(session SessionProvider, opts Options) *Client {
	if opts.LearnBaseURL == "" {
		opts.LearnBaseURL = "https://learn.tsinghua.edu.cn"
	}
	if opts.RegistrarBaseURL == "" {
		opts.RegistrarBaseURL = "https://zhjw.cic.tsinghua.edu.cn"
	}
	opts.LearnBaseURL = strings.TrimRight(opts.LearnBaseURL, "/")
	opts.RegistrarBaseURL = strings.TrimRight(opts.RegistrarBaseURL, "/")
	if opts.MaxConcurrency <= 0 {
		opts.MaxConcurrency = 6
	}
	return &Client{session: session, opts: opts}
}

func (c *Client) language() model.Language {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.session.Language() == model.LanguageEN {
		return model.LanguageEN
	}
	return model.LanguageZH
}

func (c *Client) token(ctx context.Context, expired string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Another worker may already have replaced the expired token.
	var err error
	if current := c.session.CSRFToken(); current == "" {
		err = c.session.EnsureSession(ctx)
	} else if current == expired {
		err = c.session.RefreshSession(ctx)
	}
	if err != nil {
		return "", err
	}
	token := c.session.CSRFToken()
	if token == "" {
		return "", model.NewAppError(model.ErrAuthRequired, "missing session token")
	}
	return token, nil
}

type bodyFactory func() (io.Reader, string, error)

func (c *Client) fetchWithToken(ctx context.Context, method, rawURL string, bodyFn bodyFactory) (*http.Response, error) {
	base, err := url.Parse(c.opts.LearnBaseURL)
	if err != nil {
		return nil, model.NewAppError(model.ErrInvalidArgs, "invalid Web Learning URL")
	}
	u, err := base.Parse(rawURL)
	if err != nil || u.User != nil || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) {
		return nil, model.NewAppError(model.ErrInvalidArgs, "expected a Web Learning URL")
	}
	token, err := c.token(ctx, "")
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		q := u.Query()
		q.Set("_csrf", token)
		u.RawQuery = q.Encode()
		var body io.Reader
		var contentType string
		if bodyFn != nil {
			body, contentType, err = bodyFn()
			if err != nil {
				return nil, err
			}
		}
		req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
		if err != nil {
			return nil, model.NewAppError(model.ErrInvalidArgs, "invalid request")
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := c.do(req)
		if err != nil {
			return nil, networkError(err)
		}
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized || strings.Contains(resp.Request.URL.String(), "login_timeout") {
			_ = resp.Body.Close()
			if attempt > 0 {
				return nil, model.NewAppError(model.ErrAuthRequired, "session expired after refresh")
			}
			token, err = c.token(ctx, token)
			if err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			return nil, statusError(resp)
		}
		return resp, nil
	}
}

// Redirects must not forward credentials in Referer or replay an upload to
// a different origin. Preserve the provider's redirect policy and cookie jar.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	client := *c.session.HTTPClient()
	check := client.CheckRedirect
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		next.Header.Del("Referer")
		if next.URL.Scheme != req.URL.Scheme || !strings.EqualFold(next.URL.Host, req.URL.Host) {
			if next.Body != nil || next.URL.Query().Has("_csrf") {
				return http.ErrUseLastResponse
			}
		}
		if check != nil {
			return check(next, via)
		}
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return nil
	}
	return client.Do(req)
}

func statusError(resp *http.Response) error {
	return model.NewAppError(model.ErrUpstream, fmt.Sprintf("upstream returned HTTP %d", resp.StatusCode))
}

func networkError(err error) error {
	// url.Error includes the request URL, which can carry a CSRF token or ticket.
	var e *url.Error
	if errors.As(err, &e) {
		err = e.Err
	}
	app := model.NewAppError(model.ErrNetwork, "request failed")
	app.Cause = err
	app.Retryable = true
	return app
}

func (c *Client) request(ctx context.Context, path string, body bodyFactory) (*http.Response, error) {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	return c.fetchWithToken(ctx, method, c.opts.LearnBaseURL+path, body)
}

func (c *Client) document(ctx context.Context, rawURL string) (*goquery.Document, error) {
	resp, err := c.fetchWithToken(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	return goquery.NewDocumentFromReader(resp.Body)
}

func form(fields map[string]string) bodyFactory { return multipartForm(fields, "", nil) }

func multipartForm(fields map[string]string, filename string, data []byte) bodyFactory {
	return func() (io.Reader, string, error) {
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for k, v := range fields {
			if err := w.WriteField(k, v); err != nil {
				return nil, "", err
			}
		}
		if filename != "" {
			f, err := w.CreateFormFile("fileupload", filename)
			if err != nil {
				return nil, "", err
			}
			if _, err = f.Write(data); err != nil {
				return nil, "", err
			}
		}
		if err := w.Close(); err != nil {
			return nil, "", err
		}
		return &b, w.FormDataContentType(), nil
	}
}

func page(courseID string, category ...string) bodyFactory {
	type filter struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	filters := []filter{}
	if courseID != "" {
		filters = append(filters, filter{"wlkcid", courseID})
	}
	if len(category) > 0 {
		filters = append(filters, filter{"kjflid", category[0]})
	}
	b, _ := json.Marshal(filters)
	return form(map[string]string{"aoData": string(b)})
}

func withQuery(path string, params ...string) string {
	q := url.Values{}
	for i := 0; i < len(params); i += 2 {
		q.Set(params[i], params[i+1])
	}
	return path + "?" + q.Encode()
}

func (c *Client) raw(s string) string {
	if c.opts.IncludeRawHTML {
		return s
	}
	return ""
}

// parallel preserves input order by giving each worker its own result index.
func (c *Client) parallel(ctx context.Context, n int, work func(int) error) error {
	jobs := make(chan int)
	var wg sync.WaitGroup
	var first error
	var once sync.Once
	for range min(n, c.opts.MaxConcurrency) {
		wg.Go(func() {
			for i := range jobs {
				if err := work(i); err != nil {
					once.Do(func() { first = err })
				}
			}
		})
	}
	for i := 0; i < n && ctx.Err() == nil; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return first
}
