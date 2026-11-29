package hub

import (
	"io/fs"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Light and dark mode (R-FQ25, W-KMAY): every colour in the UI comes from the theme's palette,
// so it follows the chosen mode, and every pair of text colour and background it is drawn on
// is readable in both.

var cssVarRe = regexp.MustCompile(`--([a-z]+):(#[0-9a-fA-F]{3,6})`)

// palettes are the light palette and the dark one, as the stylesheet defines them.
func palettes(t *testing.T, css string) (light, dark map[string]string) {
	t.Helper()
	var darkBlocks []map[string]string
	for _, line := range strings.Split(css, "\n") {
		vars := map[string]string{}
		for _, m := range cssVarRe.FindAllStringSubmatch(line, -1) {
			vars[m[1]] = strings.ToLower(m[2])
		}
		switch {
		case strings.HasPrefix(line, ":root {"):
			light = vars
		case strings.HasPrefix(line, ":root[data-theme=dark] {"), strings.HasPrefix(line, "@media (prefers-color-scheme: dark) {"):
			darkBlocks = append(darkBlocks, vars)
		}
	}
	if len(light) == 0 || len(darkBlocks) != 2 {
		t.Fatalf("expected a light palette and two dark ones (chosen, and the system's); found %d light vars and %d dark blocks", len(light), len(darkBlocks))
	}
	for k, v := range darkBlocks[0] {
		if darkBlocks[1][k] != v {
			t.Errorf("the chosen dark palette and the system's differ at --%s: %s and %s", k, v, darkBlocks[1][k])
		}
	}
	if len(darkBlocks[0]) != len(darkBlocks[1]) {
		t.Errorf("the chosen dark palette and the system's have different variables")
	}
	for k := range light {
		if _, ok := darkBlocks[0][k]; !ok {
			t.Errorf("--%s has a light value but no dark one: it would keep its light colour in dark mode", k)
		}
	}
	return light, darkBlocks[0]
}

func luminance(hex string) float64 {
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	var l [3]float64
	for i := 0; i < 3; i++ {
		v, _ := strconv.ParseUint(hex[2*i:2*i+2], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		l[i] = c
	}
	return 0.2126*l[0] + 0.7152*l[1] + 0.0722*l[2]
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

var (
	styleBlockRe = regexp.MustCompile(`(?s)<style>(.*?)</style>`)
	styleAttrRe  = regexp.MustCompile(`style="([^"]*)"`)
)

// uiCSS is every style the UI's templates hold: their <style> blocks and style attributes, one
// rule or attribute per line as written. Lines of script that mention a colour or background are
// added too, so a colour a script sets is checked like one in the stylesheet. The rest of the
// markup is left out, so an anchor like href="#add" isn't taken for a colour.
func uiCSS(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	err := fs.WalkDir(uiFiles, "ui", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := uiFiles.ReadFile(p)
		if err != nil {
			return err
		}
		page := string(data)
		for _, m := range styleBlockRe.FindAllStringSubmatch(page, -1) {
			b.WriteString(m[1] + "\n")
		}
		for _, m := range styleAttrRe.FindAllStringSubmatch(page, -1) {
			b.WriteString(m[1] + "\n")
		}
		for _, line := range strings.Split(styleBlockRe.ReplaceAllString(page, ""), "\n") {
			if strings.Contains(line, ".style.") && (strings.Contains(line, "color") || strings.Contains(line, "background")) {
				b.WriteString(line + "\n")
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestThemePalette(t *testing.T) {
	all := uiCSS(t)
	light, dark := palettes(t, all)

	// No colour is written into a template outside the palettes, except the unlocked padlock's
	// dark red, which is the same in both modes on purpose (I-J843).
	hexRe := regexp.MustCompile(`#[0-9a-fA-F]{6}\b|#[0-9a-fA-F]{3}\b|\brgba?\(`)
	for _, line := range strings.Split(all, "\n") {
		if strings.HasPrefix(line, ":root") || strings.HasPrefix(line, "@media (prefers-color-scheme") {
			continue
		}
		for _, m := range hexRe.FindAllString(line, -1) {
			ok := (m == "#8a1f1f" && strings.Contains(line, ".lock.unlocked")) ||
				(m == "rgba(" && strings.Contains(line, "box-shadow:0 4px 14px rgba(0,0,0,.12)"))
			if !ok {
				t.Errorf("a colour fixed for one mode (%s): %s", m, strings.TrimSpace(line))
			}
		}
	}

	// Every rule that sets both a background and a text colour from the palette, and the pairs the
	// page is built on (text on the page, on cards, on the default badge, on a primary button),
	// read at least 4.5:1 in both modes.
	pairs := [][2]string{{"fg", "bg"}, {"fg", "card"}, {"muted", "bg"}, {"muted", "card"},
		{"accent", "bg"}, {"accent", "card"}, {"onaccent", "accent"}, {"fg", "line"},
		{"fg", "ownerbg"}, {"fg", "warnbg"}, {"muted", "ownerbg"}, {"muted", "warnbg"}}
	ruleRe := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	bgRe := regexp.MustCompile(`background:var\(--([a-z]+)\)`)
	fgRe := regexp.MustCompile(`(?:^|[;\s])color:var\(--([a-z]+)\)`)
	for _, m := range ruleRe.FindAllStringSubmatch(all, -1) {
		bg, fg := bgRe.FindStringSubmatch(m[2]), fgRe.FindStringSubmatch(m[2])
		if bg != nil && fg != nil {
			pairs = append(pairs, [2]string{fg[1], bg[1]})
		}
	}
	for _, p := range pairs {
		for mode, pal := range map[string]map[string]string{"light": light, "dark": dark} {
			fg, bg := pal[p[0]], pal[p[1]]
			if fg == "" || bg == "" {
				t.Errorf("--%s or --%s isn't in the %s palette", p[0], p[1], mode)
				continue
			}
			// The archived badge (--muted on --line) is dimmed on purpose, to set archived rows
			// apart; it is held to 4:1, still clearly readable at its size, rather than 4.5:1.
			floor := 4.5
			if p == [2]string{"muted", "line"} {
				floor = 4.0
			}
			if c := contrast(fg, bg); c < floor {
				t.Errorf("%s mode: --%s on --%s is %.2f:1, under %.1f:1", mode, p[0], p[1], c, floor)
			}
		}
	}
}

// Every state a status badge can show has a style that sets its text and background together,
// or none (the default badge: the page's text on --line), never only one of them.
func TestThemeStatusBadges(t *testing.T) {
	all := uiCSS(t)
	for _, s := range []string{StProposed, StReady, StRunning, StParked, StHeld, StBlocked, StWaiting, StDone, StFailed, StStopped, StDropped,
		AuQueued, AuRunning, AuDone, AuFailed, AuStopped, AuInterrupted, "archived"} {
		re := regexp.MustCompile(`\.st\.` + s + `\b[^{]*\{([^}]*)\}`)
		for _, m := range re.FindAllStringSubmatch(all, -1) {
			hasBg, hasFg := strings.Contains(m[1], "background:"), regexp.MustCompile(`(?:^|[;\s])color:`).MatchString(m[1])
			if hasBg != hasFg {
				t.Errorf(".st.%s sets only its background or only its text colour: %s", s, m[1])
			}
		}
	}
}

// Nothing that holds text is faded with opacity: it blends the text and its background toward
// the page and can drop them below a readable contrast in either mode (AU-7, AF-16). Only the
// header's icon controls are dimmed this way, while they are inactive, and the robot's pulse.
func TestThemeNoFadedText(t *testing.T) {
	ruleRe := regexp.MustCompile(`([^{}]+)\{([^{}]*)\}`)
	opRe := regexp.MustCompile(`opacity:\s*(0?\.\d+|0)\b`)
	icons := []string{".theme button", ".stop", ".bot", "50%"}
	css := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(uiCSS(t), "")
	for _, m := range ruleRe.FindAllStringSubmatch(css, -1) {
		if !opRe.MatchString(m[2]) {
			continue
		}
		sel, ok := strings.TrimSpace(m[1]), false
		for _, p := range icons {
			ok = ok || strings.HasPrefix(sel, p)
		}
		if !ok {
			t.Errorf("%s is faded with opacity (%s); set it apart with a palette colour instead", sel, opRe.FindString(m[2]))
		}
	}
}
