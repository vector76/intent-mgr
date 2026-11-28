package hub

import (
	"strings"
	"testing"
)

func TestRenderMarkdown(t *testing.T) {
	cases := []struct{ in, want string }{
		{"**Where things stand:**\n- one\n- two", "<p><b>Where things stand:</b></p>\n<ul><li>one</li><li>two</li></ul>\n"},
		{"line one\nline two\n\nnext", "<p>line one<br>line two</p>\n<p>next</p>\n"},
		{"1. a\n2. b", "<ol><li>a</li><li>b</li></ol>\n"},
		{"## Heading", "<p class=\"mdh\"><b>Heading</b></p>\n"},
		{"run `a **b** <c>` now", "<p>run <code>a **b** &lt;c&gt;</code> now</p>\n"},
		{"```\nif a < b {\n```", "<pre class=\"code\"><code>if a &lt; b {</code></pre>\n"},
		{"<script>alert(1)</script>", "<p>&lt;script&gt;alert(1)&lt;/script&gt;</p>\n"},
		{"[x](javascript:alert(1))", "<p>[x](javascript:alert(1))</p>\n"},
		{"[docs](https://example.com/a?b=1&c=2)", "<p><a href=\"https://example.com/a?b=1&amp;c=2\">docs</a></p>\n"},
		{"an *emphasis* and a_snake_name and 2*3*4", "<p>an <i>emphasis</i> and a_snake_name and 2*3*4</p>\n"},
		{"- item\n  more of it\nafter", "<ul><li>item<br>more of it</li></ul>\n<p>after</p>\n"},
	}
	for _, c := range cases {
		if got := string(renderMarkdown(c.in)); got != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	for _, in := range []string{"<img src=x onerror=1>", "**<b>**", "`", "```\n<x>", "[a](\"onmouseover=1)"} {
		if got := string(renderMarkdown(in)); strings.Contains(got, "<img") || strings.Contains(got, "<x>") || strings.Contains(got, "\"onmouseover") {
			t.Errorf("%q not escaped: %q", in, got)
		}
	}
}
