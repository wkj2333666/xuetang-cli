package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

// Registrar requests use the session cookie jar, never a Web Learning CSRF token.
func (c *Client) registrar(ctx context.Context, path string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.opts.RegistrarBaseURL+path, nil)
	if err != nil {
		return nil, model.NewAppError(model.ErrInvalidArgs, "invalid registrar URL")
	}
	resp, err := c.do(req)
	if err != nil {
		return nil, networkError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp)
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) loginRegistrar(ctx context.Context) error {
	resp, err := c.request(ctx, "/b/wlxt/common/auth/gnt", form(map[string]string{"appId": "ALL_ZHJW"}))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return networkError(err)
	}
	ticket := strings.Trim(strings.TrimSpace(string(data)), "\"")
	if ticket == "" {
		return invalidResponse()
	}
	_, err = c.registrar(ctx, withQuery("/j_acegi_login.do", "url", "/", "ticket", ticket))
	return err
}

func (c *Client) GetCalendar(ctx context.Context, startDate, endDate string, graduate bool) ([]model.CalendarEvent, error) {
	const layout = "20060102"
	const callback = "xt_cli_jsonp"
	start, e1 := time.Parse(layout, startDate)
	end, e2 := time.Parse(layout, endDate)
	if e1 != nil || e2 != nil || start.After(end) {
		return nil, model.NewAppError(model.ErrInvalidArgs, "expected an ordered YYYYMMDD date range")
	}
	if err := c.loginRegistrar(ctx); err != nil {
		return nil, err
	}
	method := "bks_jxrl_all"
	if graduate {
		method = "yjs_jxrl_all"
	}
	seen := map[model.CalendarEvent]bool{}
	out := []model.CalendarEvent{}
	for !start.After(end) {
		last := start.AddDate(0, 0, 28)
		if last.After(end) {
			last = end
		}
		data, err := c.registrar(ctx, withQuery("/jxmh_out.do", "m", method, "p_start_date", start.Format(layout), "p_end_date", last.Format(layout), "jsoncallback", callback))
		if err != nil {
			return nil, err
		}
		payload, err := parser.ExtractJSONP(string(data), callback)
		var events []row
		if err != nil || json.Unmarshal(payload, &events) != nil || events == nil {
			return nil, model.NewAppError(model.ErrUpstream, "invalid registrar calendar response")
		}
		for _, r := range events {
			event := model.CalendarEvent{
				Location:   r.str("dd"),
				Status:     r.str("fl"),
				StartTime:  r.str("kssj"),
				EndTime:    r.str("jssj"),
				Date:       r.str("nq"),
				CourseName: r.str("nr"),
			}
			if !seen[event] {
				out = append(out, event)
				seen[event] = true
			}
		}
		start = last.AddDate(0, 0, 1)
	}
	return out, nil
}
