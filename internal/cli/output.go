package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"text/tabwriter"
	"unicode"
)

func writeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// Use the same field names and omission rules as the JSON representation.
// Details use key/value rows. Lists use a compact set of identifying columns.
func render(out io.Writer, format string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err = dec.Decode(&v); err != nil {
		return err
	}
	var buf strings.Builder
	p := printer{&buf, format == "markdown"}
	p.value(v)
	_, err = io.WriteString(out, buf.String())
	return err
}

type printer struct {
	out io.Writer
	md  bool
}

func cell(v any) string {
	if v == nil {
		return ""
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, fmt.Sprint(v))
}

func (p printer) table(header []string, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	if p.md {
		for _, row := range append([][]string{header, slices.Repeat([]string{"---"}, len(header))}, rows...) {
			for _, v := range row {
				_, _ = fmt.Fprintf(p.out, "| %s ", strings.ReplaceAll(v, "|", "\\|"))
			}
			_, _ = fmt.Fprintln(p.out, "|")
		}
		_, _ = fmt.Fprintln(p.out)
		return
	}
	w := tabwriter.NewWriter(p.out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, strings.ToUpper(strings.Join(header, "\t")))
	for _, r := range rows {
		_, _ = fmt.Fprintln(w, strings.Join(r, "\t"))
	}
	_ = w.Flush()
}

func (p printer) value(v any) {
	switch x := v.(type) {
	case map[string]any:
		var rows [][]string
		var nested []string
		for _, key := range slices.Sorted(maps.Keys(x)) {
			switch x[key].(type) {
			case []any, map[string]any:
				nested = append(nested, key)
			default:
				rows = append(rows, []string{key, cell(x[key])})
			}
		}
		p.table([]string{"field", "value"}, rows)
		for _, key := range nested {
			prefix := ""
			if p.md {
				prefix = "### "
			}
			_, _ = fmt.Fprintf(p.out, "\n%s%s\n", prefix, strings.ReplaceAll(key, "_", " "))
			p.value(x[key])
		}
	case []any:
		if len(x) == 0 {
			_, _ = fmt.Fprintln(p.out, "(none)")
			return
		}
		if _, ok := x[0].(map[string]any); !ok {
			for _, item := range x {
				_, _ = fmt.Fprintln(p.out, "-", cell(item))
			}
			return
		}
		var header []string
		for _, key := range strings.Fields("id board_id student_id real_name date start_time end_time course_name title name course_number type deadline urgency time_remaining submitted graded size is_new has_read publish_time content location status path bytes skipped") {
			for _, item := range x {
				if _, ok := item.(map[string]any)[key]; ok {
					header = append(header, key)
					break
				}
			}
		}
		var rows [][]string
		for _, item := range x {
			obj := item.(map[string]any)
			if len(header) == 0 || obj["options"] != nil {
				p.value(obj)
				continue
			}
			row := make([]string, len(header))
			for i, key := range header {
				row[i] = cell(obj[key])
				if key == "content" && len([]rune(row[i])) > 80 {
					row[i] = string([]rune(row[i])[:80]) + "…"
				}
			}
			rows = append(rows, row)
		}
		p.table(header, rows)
	default:
		_, _ = fmt.Fprintln(p.out, cell(x))
	}
}
