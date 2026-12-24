package parser

import (
	"strings"

	"golang.org/x/net/html"
)

// HTMLToText treats source indentation as spaces and block boundaries as newlines.
func HTMLToText(rawHTML string) string {
	root, err := html.Parse(strings.NewReader(rawHTML))
	if err != nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(strings.ReplaceAll(n.Data, "\n", " "))
			return
		}
		var href string
		block := false
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "head":
				return
			case "br":
				b.WriteByte('\n')
				return
			case "p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6":
				block = true
				b.WriteByte('\n')
			case "td", "th":
				b.WriteByte(' ')
			case "a":
				for _, a := range n.Attr {
					if a.Key == "href" {
						href = strings.TrimSpace(a.Val)
					}
				}
			}
		}
		start := b.Len()
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if block {
			b.WriteByte('\n')
		}
		if href != "" && !strings.HasPrefix(href, "#") && !strings.HasPrefix(strings.ToLower(href), "javascript:") {
			label := strings.TrimSpace(b.String()[start:])
			if label == "" {
				b.WriteString(href)
			} else if label != href {
				b.WriteString(" (" + href + ")")
			}
		}
	}
	walk(root)
	var lines []string
	for line := range strings.SplitSeq(b.String(), "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}
