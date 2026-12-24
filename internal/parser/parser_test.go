package parser

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/wkj2333666/xuetang-cli/internal/model"
)

func TestDecoding(t *testing.T) {
	for _, prefix := range []string{"", "\xC2\x9E\xC3\xA9\x65", "\x9E\xE9\x65", "\xE9\x65"} {
		raw := prefix + "A &amp; B"
		if got := DecodeHTML(raw); got != "A & B" {
			t.Errorf("prefix %q: %q", prefix, got)
		}
		for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
			if got := DecodeBase64HTML(" " + encoding.EncodeToString([]byte(raw)) + "\n"); got != "A & B" {
				t.Errorf("base64 %q: %q", prefix, got)
			}
		}
	}
	if DecodeBase64HTML("") != "" || DecodeBase64HTML(" &amp; ") != "&" || TrimAndDefine(" a ") != "a" || TrimAndDecode(" &lt; ") != "<" {
		t.Error("trim or fallback")
	}
}

func TestHTMLToText(t *testing.T) {
	for input, want := range map[string]string{
		`<head><title>Hidden</title></head><h1>Title</h1><p>One &amp; two<br>  three</p><style>body{}</style><script>hidden</script><div> A
 B </div><ul><li>X</li><li>Y</li></ul><table><tr><td>1</td><td>2</td></tr><tr><td>3</td></tr></table>`: "Title\nOne & two\nthree\nA B\nX\nY\n1 2\n3",
		`<a href="/docs"><b>Read</b> more</a> <a href="#a">here</a> <a href="javascript:void(0)">ignore</a>`: "Read more (/docs) here ignore",
		`<a href="https://example.invalid">https://example.invalid</a><br><br><br><a href="/next"></a>`:      "https://example.invalid\n/next",
		"": "", "a&nbsp;  b": "a b",
	} {
		if got := HTMLToText(input); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestFormats(t *testing.T) {
	for n, want := range map[int64]string{0: "0B", 1023: "1023B", 1024: "1.00K", 1536: "1.50K", 1 << 20: "1.00M", 1 << 30: "1.00G"} {
		if got := FormatFileSize(n); got != want {
			t.Errorf("size %d: %s", n, got)
		}
	}
	for n, want := range []model.SemesterType{model.SemesterUnknown, model.SemesterFall, model.SemesterSpring, model.SemesterSummer, model.SemesterUnknown} {
		if ParseSemesterType(n) != want {
			t.Errorf("term %d", n)
		}
	}
	for score, want := range map[float64]string{-100: "checked", -99: "A+", -98: "A", -92: "A-", -87: "B+", -85: "distinction", -82: "B", -78: "B-", -74: "C+", -71: "C", -68: "C-", -67: "G", -66: "D+", -64: "D", -65: "exempted course", -63: "pass", -62: "EX", -61: "exemption", -60: "pass", -59: "failure", -55: "W", -51: "I", -50: "incomplete", -31: "NA", -30: "F", 95: "", -98.5: ""} {
		if GradeLevelFromScore(score) != want {
			t.Errorf("grade %v", score)
		}
	}
}

func TestTime(t *testing.T) {
	want := time.Date(2024, 1, 1, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	for _, v := range []any{float64(want.UnixMilli()), want.Unix(), json.Number("1704038400000"), "2023-12-31T16:00:00Z", "2024-01-01 00:00:00", "2024-01-01 00:00", "2024-01-01"} {
		if got, ok := ParseFlexibleTime(v); !ok || !got.Equal(want) {
			t.Errorf("%v: %v %v", v, got, ok)
		}
	}
	for _, v := range []any{nil, "", "2024-02-30", true, json.Number("NaN")} {
		if _, ok := ParseFlexibleTime(v); ok {
			t.Errorf("accepted %v", v)
		}
	}
}

func TestJSONP(t *testing.T) {
	got, err := ExtractJSONP(` cb ( ["(a)"] ); `, "cb")
	if err != nil || string(got) != `["(a)"]` {
		t.Fatal(string(got), err)
	}
	for _, s := range []string{"cbx([])", "cb(oops)", "cb([]);evil()", "[]", "cb("} {
		if _, err := ExtractJSONP(s, "cb"); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestSanitizeFilename(t *testing.T) {
	if SanitizeFilename("..") != "download" || SanitizeFilename(" 讲义.pdf ") != "讲义.pdf" {
		t.Fatal("fallback or Unicode")
	}
	for _, s := range []string{" ../.secret", "a..b", "..\\..\\x", "...", "a\x00b", "./../.", ""} {
		if got := SanitizeFilename(s); got == "" || strings.ContainsAny(got, "/\\\x00") || strings.HasPrefix(got, ".") || strings.Contains(got, "..") {
			t.Errorf("unsafe %q", got)
		}
	}
}
