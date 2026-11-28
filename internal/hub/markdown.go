package hub

import (
	"html"
	"html/template"
	"regexp"
	"strings"
)

// renderMarkdown turns the Markdown agents write into HTML for the UI. It covers what agents
// actually use (paragraphs, headings, lists, fenced code, bold, italic, inline code, links),
// escapes everything else, and allows only http(s) and relative links. The owner's own words
// are never passed through it: they are shown exactly as written.
func renderMarkdown(s string) template.HTML {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	var b strings.Builder
	var para []string
	list := "" // "ul" or "ol" while a list is open
	flushPara := func() {
		if len(para) > 0 {
			b.WriteString("<p>" + strings.Join(para, "<br>") + "</p>\n")
			para = nil
		}
	}
	closeList := func() {
		if list != "" {
			b.WriteString("</li></" + list + ">\n")
			list = ""
		}
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") {
			flushPara()
			closeList()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			b.WriteString("<pre class=\"code\"><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
			continue
		}
		if trim == "" {
			flushPara()
			closeList()
			continue
		}
		if m := mdHeading.FindStringSubmatch(trim); m != nil {
			flushPara()
			closeList()
			b.WriteString("<p class=\"mdh\"><b>" + mdInline(m[2]) + "</b></p>\n")
			continue
		}
		kind, item := "", ""
		if m := mdBullet.FindStringSubmatch(line); m != nil {
			kind, item = "ul", m[1]
		} else if m := mdNumber.FindStringSubmatch(line); m != nil {
			kind, item = "ol", m[1]
		}
		if kind != "" {
			flushPara()
			if list != kind {
				closeList()
				b.WriteString("<" + kind + "><li>")
				list = kind
			} else {
				b.WriteString("</li><li>")
			}
			b.WriteString(mdInline(item))
			continue
		}
		if list != "" && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")) {
			b.WriteString("<br>" + mdInline(trim)) // continuation of a list item
			continue
		}
		closeList()
		para = append(para, mdInline(trim))
	}
	flushPara()
	closeList()
	return template.HTML(b.String())
}

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*$`)
	mdBullet  = regexp.MustCompile(`^\s{0,3}[-*+]\s+(.*)$`)
	mdNumber  = regexp.MustCompile(`^\s{0,3}\d{1,3}[.)]\s+(.*)$`)
	mdCode    = regexp.MustCompile("`([^`]+)`")
	mdLink    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	mdBold    = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	mdItalic  = regexp.MustCompile(`(^|[^\w*])\*([^*\s][^*]*?)\*($|[^\w*])|(^|[^\w])_([^_\s][^_]*?)_($|[^\w])`)
)

// mdInline renders one line's inline markup. Code spans are cut out first so nothing inside
// them is treated as markup.
func mdInline(s string) string {
	var codes []string
	s = mdCode.ReplaceAllStringFunc(s, func(m string) string {
		codes = append(codes, "<code>"+html.EscapeString(m[1:len(m)-1])+"</code>")
		return "\x00" + string(rune('A'+len(codes)-1)) + "\x00"
	})
	s = html.EscapeString(s)
	s = mdLink.ReplaceAllStringFunc(s, func(m string) string {
		p := mdLink.FindStringSubmatch(m)
		u := html.UnescapeString(p[2])
		if !(strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "/")) || strings.HasPrefix(u, "//") {
			return m
		}
		return `<a href="` + html.EscapeString(u) + `">` + p[1] + `</a>`
	})
	s = mdBold.ReplaceAllStringFunc(s, func(m string) string {
		p := mdBold.FindStringSubmatch(m)
		return "<b>" + p[1] + p[2] + "</b>"
	})
	s = mdItalic.ReplaceAllStringFunc(s, func(m string) string {
		p := mdItalic.FindStringSubmatch(m)
		if p[2] != "" {
			return p[1] + "<i>" + p[2] + "</i>" + p[3]
		}
		return p[4] + "<i>" + p[5] + "</i>" + p[6]
	})
	for i, c := range codes {
		s = strings.Replace(s, "\x00"+string(rune('A'+i))+"\x00", c, 1)
	}
	return s
}
