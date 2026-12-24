package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
	"github.com/wkj2333666/xuetang-cli/internal/parser"
)

// Web Learning uses different envelopes and mixed numeric/string encodings.
type row map[string]any

func asRow(value any) row { r, _ := value.(map[string]any); return r }
func (r row) str(keys ...string) string {
	for _, key := range keys {
		if v := r[key]; v != nil {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" {
				return s
			}
		}
	}
	return ""
}

func (r row) text(keys ...string) string { return parser.TrimAndDecode(r.str(keys...)) }
func (r row) integer(keys ...string) int { i, _ := strconv.Atoi(r.str(keys...)); return i }
func (r row) number(key string) *float64 {
	n, err := strconv.ParseFloat(r.str(key), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return nil
	}
	return &n
}

func (r row) flag(key string) bool {
	switch strings.ToLower(r.str(key)) {
	case "是", "1", "true", "yes":
		return true
	}
	return false
}

func (r row) date(keys ...string) time.Time {
	for _, key := range keys {
		if t, ok := parser.ParseFlexibleTime(r[key]); ok {
			return t
		}
	}
	return time.Time{}
}

func (r row) optionalDate(key string) *time.Time {
	if t, ok := parser.ParseFlexibleTime(r[key]); ok {
		return &t
	}
	return nil
}

func invalidResponse() error {
	return model.NewAppError(model.ErrUpstream, "unexpected Web Learning response")
}

func (c *Client) readJSON(ctx context.Context, path string, body bodyFactory) (any, error) {
	resp, err := c.request(ctx, path, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	dec := json.NewDecoder(resp.Body)
	dec.UseNumber()
	var value any
	if dec.Decode(&value) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, invalidResponse()
	}
	return value, nil
}

func (c *Client) mutate(ctx context.Context, path string, body bodyFactory) error {
	value, err := c.readJSON(ctx, path, body)
	if err != nil {
		return err
	}
	r := asRow(value)
	if r.str("result") != "success" || strings.Contains(r.str("msg"), "失败") {
		return model.NewAppError(model.ErrOperationFailed, "Web Learning rejected the operation")
	}
	return nil
}

func (c *Client) list(ctx context.Context, path string, body bodyFactory) ([]any, error) {
	value, err := c.readJSON(ctx, path, body)
	if err != nil {
		return nil, err
	}
	if r := asRow(value); r != nil {
		if status := r.str("result", "message"); status != "" && status != "success" {
			return nil, invalidResponse()
		}
		if obj, ok := r["object"]; ok {
			value = obj
		}
		if obj := asRow(value); obj != nil {
			for _, key := range []string{"resultList", "aaData", "resultsList", "rows"} {
				if v, ok := obj[key]; ok {
					value = v
					break
				}
			}
		}
	}
	if value == nil {
		return []any{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, invalidResponse()
	}
	return items, nil
}

func (c *Client) rows(ctx context.Context, path string, body bodyFactory) ([]row, error) {
	items, err := c.list(ctx, path, body)
	if err != nil {
		return nil, err
	}
	out := make([]row, len(items))
	for i, item := range items {
		out[i] = asRow(item)
		if out[i] == nil {
			return nil, invalidResponse()
		}
	}
	return out, nil
}
