package hub

import (
	"html/template"
	"strings"
)

// Shortened text that the owner can expand to its full text (R-8T7F, I-GEZ7). The inbox and
// the item page show a long question, restatement, recommendation or hold reason shortened at
// first, so long ones don't flood the page; "Show all" expands it in place to the full text,
// rendered as Markdown like the rest of agents' text (D-PM95 item 2), and "Show less" shortens
// it again. Which entries are expanded is kept by the page's script (layout.html) through the
// live refresh.

// expandAt is how long a text may be, in characters, before it is shortened.
const expandAt = 400

// expandable renders full, shortened behind a "Show all" control when it is long. key names
// the entry on the page, so it stays expanded through a refresh. short is the shortened text
// to show at first; empty means full cut to expandAt characters. A text that wasn't cut off
// is shown whole, with no control.
func expandable(key, full, short string) template.HTML {
	if short == "" {
		if len([]rune(full)) <= expandAt {
			return wrapMD(full)
		}
		short = oneLine(full, expandAt)
	}
	if short == full {
		return wrapMD(full)
	}
	k := template.HTMLEscapeString(key)
	var b strings.Builder
	b.WriteString(`<div class="expand" data-expand="` + k + `">`)
	b.WriteString(`<div class="md short">` + string(renderMarkdown(short)) + `</div>`)
	b.WriteString(`<div class="md full">` + string(renderMarkdown(full)) + `</div>`)
	b.WriteString(`<button type="button" class="small expand-toggle" aria-expanded="false">Show all</button>`)
	b.WriteString(`</div>`)
	return template.HTML(b.String())
}

func wrapMD(s string) template.HTML {
	return template.HTML(`<div class="md">` + string(renderMarkdown(s)) + `</div>`)
}

// holdText renders an item's hold reason, expandable to the full text kept beside it when the
// reason was shortened (Item.HoldFull). A full text kept for an earlier reason isn't used.
func holdText(it Item) template.HTML {
	key := "hold-" + it.ID
	if it.HoldFull != "" && it.HoldOf == it.HoldReason {
		return expandable(key, it.HoldFull, it.HoldReason)
	}
	return expandable(key, it.HoldReason, "")
}

// cutter shortens a part of a hold reason: oneLine for the short reason, the whole text for
// the full one. code marks a command or a tool call's input, shown as code in the full text.
type cutter func(s string, n int, code bool) string

func cutShort(s string, n int, _ bool) string { return oneLine(s, n) }

func cutFull(s string, _ int, code bool) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if code {
		if !strings.Contains(s, "\n") && !strings.Contains(s, "`") {
			return "`" + s + "`"
		}
		return blockStart + "```\n" + strings.ReplaceAll(s, "```", "` ` `") + "\n```" + blockEnd
	}
	if strings.Contains(s, "\n") {
		return blockStart + s + blockEnd
	}
	return s
}

// A block of quoted text in a full hold reason is set off as its own paragraphs, between
// these marks; tidyFull turns them into blank lines. Only the hub's words around the marks
// are tidied, never the quoted text itself.
const blockStart, blockEnd = "\x01", "\x02"

// tidyFull finishes a full hold reason built with cutFull: no space is left before a block,
// and a sentence that goes on after one starts its own paragraph, without the leftover
// ". " or ": ".
func tidyFull(s string) string {
	s = strings.ReplaceAll(s, " "+blockStart, blockStart)
	s = strings.ReplaceAll(s, blockEnd+". ", blockEnd)
	s = strings.ReplaceAll(s, blockEnd+": ", blockEnd)
	s = strings.ReplaceAll(s, blockStart, "\n\n")
	s = strings.ReplaceAll(s, blockEnd, "\n\n")
	return strings.TrimSpace(s)
}
