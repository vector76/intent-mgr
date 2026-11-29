package kit

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Golden files: what imgr's kit commands print and leave behind for a run of steps, kept in
// testdata/ and compared on every run. They were first written when the same steps gave the
// same results from the Python kit's tools; since R-PJP0 no parity with those is kept, and
// the files are imgr's own record of its behaviour. After a deliberate change, rewrite them
// with go test ./internal/kit -update and read the diff before committing it.

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata/ from what the code does now")

// goldenSecrets are the likely secrets the tests build at run time. A golden file shows each
// by a name, so that no file in the repository holds one.
func goldenSecrets() [][2]string {
	return [][2]string{
		{fakeToken(), "<TOKEN>"},
		{"Q1w2E3r4T5y6U7xx", "<PASSWORD-XX>"},
		{"Q1w2E3r4T5y6U7", "<PASSWORD>"},
		{"Pa55w0rdXyz", "<URL-PASSWORD>"},
	}
}

// rootPathRe is a path in a fixture's folders, once normalized to start with <ROOT>.
var rootPathRe = regexp.MustCompile(`<ROOT>[^\s"'();,]*`)

// controlRe are the control characters a golden file shows by name: all but tab and newline.
var controlRe = regexp.MustCompile("[\x00-\x08\x0b-\x1f\x7f]")

// golden compares got with testdata/NAME.golden. A carriage return is written as <CR> and
// any other control character but tab and newline as <U+XXXX>, so that neither git's
// line-end conversion nor an editor can change the file, and a fixture's paths with / on
// every platform.
func golden(t *testing.T, name, got string) {
	t.Helper()
	for _, s := range goldenSecrets() {
		got = strings.ReplaceAll(got, s[0], s[1])
	}
	got = strings.ReplaceAll(got, "\r", "<CR>")
	got = controlRe.ReplaceAllStringFunc(got, func(c string) string { return fmt.Sprintf("<U+%04X>", c[0]) })
	got = rootPathRe.ReplaceAllStringFunc(got, func(p string) string { return strings.ReplaceAll(p, `\`, "/") })
	p := filepath.Join("testdata", filepath.FromSlash(name)+".golden")
	if *updateGolden {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%v (go test ./internal/kit -update writes it)", err)
	}
	want := strings.ReplaceAll(string(data), "\r\n", "\n")
	if want == got {
		return
	}
	wl, gl := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(wl) || i < len(gl); i++ {
		var w, g string
		if i < len(wl) {
			w = wl[i]
		}
		if i < len(gl) {
			g = gl[i]
		}
		if w != g || i >= len(wl) || i >= len(gl) {
			t.Errorf("%s differs from line %d:\nwant: %q\ngot:  %q\n(go test ./internal/kit -update rewrites it; read the diff first)", p, i+1, w, g)
			return
		}
	}
}
