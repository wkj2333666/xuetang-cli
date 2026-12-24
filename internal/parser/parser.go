// Package parser normalizes Web Learning and registrar response fields.
package parser

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func DecodeHTML(raw string) string {
	s := html.UnescapeString(raw)
	for _, p := range []string{"\xc2\x9e\xc3\xa9\x65", "\x9e\xe9\x65", "\xe9\x65", "Â\u009eÃ©e", "ée"} {
		if strings.HasPrefix(s, p) {
			return s[len(p):]
		}
	}
	return s
}

func DecodeBase64HTML(raw string) string {
	s := strings.TrimSpace(raw)
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(s)
	}
	decoded := DecodeHTML(string(b))
	if err != nil || !utf8.ValidString(decoded) {
		return DecodeHTML(s)
	}
	return decoded
}

func TrimAndDefine(raw string) string { return strings.TrimSpace(raw) }
func TrimAndDecode(raw string) string { return strings.TrimSpace(DecodeHTML(strings.TrimSpace(raw))) }

func FormatFileSize(size int64) string {
	switch {
	case size < 1<<10:
		return fmt.Sprintf("%dB", size)
	case size < 1<<20:
		return fmt.Sprintf("%.2fK", float64(size)/(1<<10))
	case size < 1<<30:
		return fmt.Sprintf("%.2fM", float64(size)/(1<<20))
	default:
		return fmt.Sprintf("%.2fG", float64(size)/(1<<30))
	}
}

func ParseSemesterType(n int) model.SemesterType {
	switch n {
	case 1:
		return model.SemesterFall
	case 2:
		return model.SemesterSpring
	case 3:
		return model.SemesterSummer
	default:
		return model.SemesterUnknown
	}
}

var grades = map[float64]string{
	-100: "checked", -99: "A+", -98: "A", -92: "A-", -87: "B+", -85: "distinction", -82: "B", -78: "B-", -74: "C+", -71: "C", -68: "C-", -67: "G", -66: "D+", -64: "D", -65: "exempted course", -63: "pass", -62: "EX", -61: "exemption", -60: "pass", -59: "failure", -55: "W", -51: "I", -50: "incomplete", -31: "NA", -30: "F",
}

func GradeLevelFromScore(score float64) string { return grades[score] }

func ExtractJSONP(body, callbackName string) ([]byte, error) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(body), ";"))
	tail, ok := strings.CutPrefix(s, callbackName)
	tail = strings.TrimSpace(tail)
	if callbackName == "" || !ok || !strings.HasPrefix(tail, "(") || !strings.HasSuffix(tail, ")") {
		return nil, errors.New("unexpected JSONP wrapper")
	}
	data := []byte(strings.TrimSpace(tail[1 : len(tail)-1]))
	if !json.Valid(data) {
		return nil, errors.New("invalid JSONP payload")
	}
	return data, nil
}

var shanghai = time.FixedZone("Asia/Shanghai", 8*60*60)

func ParseFlexibleTime(raw any) (time.Time, bool) {
	var n float64
	switch v := raw.(type) {
	case int64:
		if v >= 1e12 || v <= -1e12 {
			return time.UnixMilli(v).In(shanghai), true
		}
		return time.Unix(v, 0).In(shanghai), true
	case int:
		return ParseFlexibleTime(int64(v))
	case float64:
		n = v
	case json.Number:
		return ParseFlexibleTime(string(v))
	case string:
		s := strings.TrimSpace(v)
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02 15:04", time.DateOnly} {
			if t, err := time.ParseInLocation(layout, s, shanghai); err == nil {
				return t, true
			}
		}
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return ParseFlexibleTime(i)
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return time.Time{}, false
		}
		n = f
	default:
		return time.Time{}, false
	}
	if math.IsNaN(n) || math.Abs(n) >= 1<<63 {
		return time.Time{}, false
	}
	if math.Abs(n) >= 1e12 {
		return ParseFlexibleTime(int64(n))
	}
	sec, fraction := math.Modf(n)
	return time.Unix(int64(sec), int64(fraction*1e9)).In(shanghai), true
}

func SanitizeFilename(name string) string {
	s := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("/\\:*?\"<>|", r) {
			return '_'
		}
		return r
	}, name)
	s = strings.TrimFunc(s, func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
	s = strings.ReplaceAll(s, "..", "_")
	if strings.Trim(s, "_. ") == "" {
		return "download"
	}
	return s
}
