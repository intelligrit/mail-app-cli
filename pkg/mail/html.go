package mail

import (
	"bytes"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// htmlToText renders locally: parsing never loads images, styles, or links.
func htmlToText(source string) string {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return ""
	}
	r := textRenderer{}
	r.render(doc, 0)
	return strings.TrimSpace(r.out.String())
}

type textRenderer struct {
	out   bytes.Buffer
	lists []int // -1 for unordered lists, otherwise the next item number
}

func (r *textRenderer) space() {
	b := r.out.Bytes()
	if len(b) > 0 && b[len(b)-1] != ' ' && b[len(b)-1] != '\n' && b[len(b)-1] != '\t' {
		r.out.WriteByte(' ')
	}
}

func (r *textRenderer) text(s string) {
	for _, c := range s {
		if invisibleJunk(c) {
			continue
		}
		if unicode.IsSpace(c) {
			r.space()
		} else {
			r.out.WriteRune(c)
		}
	}
}

// Preserve characters that shape real text (including emoji joiners and
// variation selectors), along with whitespace needed by preformatted blocks.
func invisibleJunk(c rune) bool {
	switch c {
	case '\u200b', '\u2060', '\ufeff', '\u00ad', '\ufffc':
		return true
	}
	return unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t'
}

func (r *textRenderer) lineBreak(n int) {
	b := r.out.Bytes()
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t') {
		b = b[:len(b)-1]
	}
	r.out.Truncate(len(b))
	if len(b) == 0 {
		return
	}
	for i := len(b) - 1; i >= 0 && b[i] == '\n'; i-- {
		n--
	}
	for ; n > 0; n-- {
		r.out.WriteByte('\n')
	}
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hidden(n *html.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "hidden" || (a.Key == "aria-hidden" && strings.EqualFold(a.Val, "true")) {
			return true
		}
	}
	for _, declaration := range strings.Split(strings.ToLower(attr(n, "style")), ";") {
		key, value, ok := strings.Cut(declaration, ":")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "!important"))
		if (key == "display" && value == "none") ||
			(key == "visibility" && (value == "hidden" || value == "collapse")) ||
			(key == "mso-hide" && value == "all") {
			return true
		}
	}
	return false
}

func (r *textRenderer) children(n *html.Node, depth int) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		r.render(child, depth+1)
	}
}

func (r *textRenderer) render(n *html.Node, depth int) {
	if depth > 256 {
		return
	}
	if n.Type == html.TextNode {
		r.text(n.Data)
		return
	}
	if n.Type != html.ElementNode {
		if n.Type == html.DocumentNode {
			r.children(n, depth)
		}
		return
	}
	if hidden(n) {
		return
	}
	switch n.Data {
	case "head", "script", "style", "template", "noscript", "iframe", "object", "svg":
		return
	case "br":
		r.lineBreak(1)
		return
	case "img":
		if attr(n, "width") != "1" && attr(n, "height") != "1" {
			r.text(attr(n, "alt"))
		}
		return
	case "ul", "ol":
		r.lineBreak(2)
		number := -1
		if n.Data == "ol" {
			number = 1
			if start, err := strconv.Atoi(attr(n, "start")); err == nil && start > 0 {
				number = start
			}
		}
		r.lists = append(r.lists, number)
		r.children(n, depth)
		r.lists = r.lists[:len(r.lists)-1]
		r.lineBreak(2)
		return
	case "li":
		r.lineBreak(1)
		marker := "- "
		if len(r.lists) > 0 && r.lists[len(r.lists)-1] >= 0 {
			i := len(r.lists) - 1
			marker = strconv.Itoa(r.lists[i]) + ". "
			r.lists[i]++
		}
		item := textRenderer{}
		item.children(n, depth)
		text := strings.TrimSpace(item.out.String())
		if text == "" {
			return
		}
		for i, line := range strings.Split(text, "\n") {
			if i == 0 {
				r.out.WriteString(marker + line)
			} else {
				r.lineBreak(1)
				if line == "" {
					r.lineBreak(2)
				} else {
					r.out.WriteString(strings.Repeat(" ", len(marker)) + line)
				}
			}
		}
		r.lineBreak(1)
		return
	case "blockquote":
		r.lineBreak(2)
		quote := textRenderer{}
		quote.children(n, depth)
		for _, line := range strings.Split(strings.TrimSpace(quote.out.String()), "\n") {
			r.out.WriteString(strings.TrimRight("> "+line, " \t") + "\n")
		}
		r.lineBreak(2)
		return
	case "pre":
		r.lineBreak(2)
		var writePre func(*html.Node)
		writePre = func(node *html.Node) {
			if node.Type == html.TextNode {
				text := strings.Map(func(c rune) rune {
					if invisibleJunk(c) {
						return -1
					}
					return c
				}, node.Data)
				r.out.WriteString(strings.ReplaceAll(text, "\r\n", "\n"))
			} else if node.Type == html.ElementNode && !hidden(node) && node.Data != "script" && node.Data != "style" {
				for child := node.FirstChild; child != nil; child = child.NextSibling {
					writePre(child)
				}
			}
		}
		writePre(n)
		r.lineBreak(2)
		return
	case "a":
		start := r.out.Len()
		r.children(n, depth)
		label := ""
		if r.out.Len() >= start {
			label = strings.TrimSpace(string(r.out.Bytes()[start:]))
		}
		href := strings.TrimSpace(attr(n, "href"))
		u, err := url.Parse(href)
		if err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "mailto") {
			if label != "" && label != href && label != strings.TrimPrefix(href, "mailto:") {
				r.text(" (" + href + ")")
			}
		}
		return
	}
	block := false
	switch n.Data {
	case "p", "div", "section", "article", "header", "footer", "h1", "h2", "h3", "h4", "h5", "h6", "table", "hr":
		block = true
		r.lineBreak(2)
	case "tr", "dt", "dd":
		r.lineBreak(1)
	case "td", "th":
		r.space()
	}
	r.children(n, depth)
	if block {
		r.lineBreak(2)
	} else if n.Data == "tr" || n.Data == "dt" || n.Data == "dd" {
		r.lineBreak(1)
	}
}
