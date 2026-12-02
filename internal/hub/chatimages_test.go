package hub

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The test binary also stands in for a steward that looks at images: with FAKECLAUDE_IMAGES
// set, it reads its first turn's content blocks, writes them to FAKECLAUDE_OUT, and replies
// with what each image shows (the colors of its left and right halves), as a real steward
// asked "what is in this image?" would describe it.
func init() {
	if os.Getenv("FAKECLAUDE_IMAGES") != "" && os.Getenv("IMGR_ROLE") == "steward" {
		os.Exit(fakeImageSteward())
	}
}

func fakeImageSteward() int {
	session := ""
	for i, a := range os.Args {
		if (a == "--session-id" || a == "--resume") && i+1 < len(os.Args) {
			session = os.Args[i+1]
		}
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 64<<20)
	if !in.Scan() {
		return 3
	}
	first := append([]byte(nil), in.Bytes()...)
	os.WriteFile(filepath.Join(os.Getenv("FAKECLAUDE_OUT"), fmt.Sprintf("images-turn-%d.json", time.Now().UnixNano())), first, 0o600)
	var msg struct {
		Message struct{ Content json.RawMessage } `json:"message"`
	}
	json.Unmarshal(first, &msg)
	var blocks []map[string]any
	if json.Unmarshal(msg.Message.Content, &blocks) != nil {
		var s string
		json.Unmarshal(msg.Message.Content, &s)
		blocks = []map[string]any{{"type": "text", "text": s}}
	}
	emit(map[string]any{"type": "system", "subtype": "init", "permissionMode": "auto", "session_id": session, "model": "fake", "claude_code_version": "0.0.0"})
	var seen []string
	for _, b := range blocks {
		if b["type"] != "image" {
			continue
		}
		src, _ := b["source"].(map[string]any)
		data, _ := base64.StdEncoding.DecodeString(fmt.Sprint(src["data"]))
		img, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			seen = append(seen, fmt.Sprintf("an unreadable %v", src["media_type"]))
			continue
		}
		r := img.Bounds()
		seen = append(seen, fmt.Sprintf("%s on the left and %s on the right", colorName(img.At(r.Min.X, r.Min.Y)), colorName(img.At(r.Max.X-1, r.Max.Y-1))))
	}
	reply := "I see no image."
	if len(seen) > 0 {
		reply = "I see " + strings.Join(seen, "; then ") + "."
	}
	emit(map[string]any{"type": "result", "subtype": "success", "result": reply, "session_id": session})
	for in.Scan() {
	}
	return 0
}

func colorName(c color.Color) string {
	r, g, b, _ := c.RGBA()
	switch {
	case r > g && r > b:
		return "red"
	case g > r && g > b:
		return "green"
	case b > r && b > g:
		return "blue"
	}
	return "gray"
}

// halves is a PNG whose left half is one color and right half another.
func halves(left, right color.RGBA) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			if x < 20 {
				img.Set(x, y, left)
			} else {
				img.Set(x, y, right)
			}
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

var (
	red   = color.RGBA{220, 20, 20, 255}
	green = color.RGBA{20, 200, 20, 255}
	blue  = color.RGBA{20, 20, 220, 255}
)

func dataURL(data []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
}

// turns are the first lines the image steward was sent, oldest first.
func (th *testHub) turns() [][]map[string]any {
	ents, _ := os.ReadDir(th.out)
	var out [][]map[string]any
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), "images-turn-") {
			continue
		}
		data, _ := os.ReadFile(filepath.Join(th.out, e.Name()))
		var msg struct {
			Message struct{ Content json.RawMessage } `json:"message"`
		}
		json.Unmarshal(data, &msg)
		var blocks []map[string]any
		if json.Unmarshal(msg.Message.Content, &blocks) != nil {
			var s string
			json.Unmarshal(msg.Message.Content, &s)
			blocks = []map[string]any{{"type": "text", "text": s}}
		}
		out = append(out, blocks)
	}
	return out
}

func newImageHub(t *testing.T) (*testHub, string) {
	t.Setenv("FAKECLAUDE_IMAGES", "1")
	th := newTestHub(t, "noreport")
	root := makeProject(t, true)
	th.must("POST", "/v1/projects", map[string]any{"path": root, "name": "notes"})
	return th, root
}

func TestChatWithImages(t *testing.T) {
	th, root := newImageHub(t)
	rb, gb := halves(red, blue), halves(green, blue)
	words := "What is in these images?\n  Exactly as typed.  "

	sent := th.must("POST", "/v1/chat", map[string]any{"project": "notes", "text": words, "images": []string{dataURL(rb), base64.StdEncoding.EncodeToString(gb)}})
	if !strings.Contains(sent, "with 2 images") {
		t.Fatalf("sent: %s", sent)
	}
	m1 := strings.Fields(sent)[0]
	reply := th.waitReply(m1)
	if !strings.Contains(reply, "red on the left and blue on the right; then green on the left and blue on the right") {
		t.Fatalf("the steward didn't see the images: %s", reply)
	}

	// what the steward was sent: the turn's text, then the images, labeled with the message
	turns := th.turns()
	if len(turns) != 1 {
		t.Fatalf("turns: %d", len(turns))
	}
	b := turns[0]
	if len(b) != 4 || b[0]["type"] != "text" || b[1]["type"] != "text" || b[2]["type"] != "image" || b[3]["type"] != "image" {
		t.Fatalf("blocks: %v", kinds(b))
	}
	if txt := fmt.Sprint(b[0]["text"]); !strings.Contains(txt, "Message "+m1+" from the owner:\n"+words+"\n[with 2 images") {
		t.Errorf("turn text: %q", txt)
	}
	if !strings.Contains(fmt.Sprint(b[1]["text"]), "attached 2 images to message "+m1) {
		t.Errorf("label: %v", b[1]["text"])
	}
	if src := b[2]["source"].(map[string]any); src["media_type"] != "image/png" || src["data"] != base64.StdEncoding.EncodeToString(rb) {
		t.Errorf("first image block: %v", src["media_type"])
	}

	// kept in the hub's data folder with the message; the text as typed
	th.mu.Lock()
	m := *th.st.chat(m1)
	th.mu.Unlock()
	if m.Text != words || len(m.Images) != 2 || m.Images[0].File != "1.png" || m.Images[1].Type != "image/png" {
		t.Fatalf("stored message: %+v", m)
	}
	if got, _ := os.ReadFile(filepath.Join(th.cfg.Dir, "chat-images", m1, "1.png")); !bytes.Equal(got, rb) {
		t.Error("the first image isn't kept in the hub's data folder")
	}
	// and nowhere in the project
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(p, ".png") {
			t.Errorf("an image was written in the project: %s", p)
		}
		return nil
	})
	// the run log says how many, without the images
	th.mu.Lock()
	var runLog string
	for _, r := range th.st.Runs {
		runLog = r.Log
	}
	th.mu.Unlock()
	if data, _ := os.ReadFile(filepath.Join(th.cfg.Dir, "runs", runLog)); !strings.Contains(string(data), `"images":2`) ||
		strings.Contains(string(data), base64.StdEncoding.EncodeToString(rb)[:40]) {
		t.Error("the run log should say how many images were sent, and not hold them")
	}

	// the UI serves the message's images, and nothing else from the data folder
	resp, err := http.Get(th.URL() + "/chat-images/" + m1 + "/2.png")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !bytes.Equal(got, gb) {
		t.Errorf("serving the image: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, p := range []string{"/chat-images/" + m1 + "/3.png", "/chat-images/" + m1 + "/..%2F..%2Fstate.json", "/chat-images/M-99/1.png"} {
		if resp, err := http.Get(th.URL() + p); err == nil {
			if resp.StatusCode == 200 {
				t.Errorf("%s was served", p)
			}
			resp.Body.Close()
		}
	}
	// the chat page shows them, openable full size
	page := getPage(t, th, "/chat/notes")
	if !strings.Contains(page, `<a href="/chat-images/`+m1+`/1.png" target="_blank"`) {
		t.Error("the chat page doesn't show the images")
	}
	if log := th.must("GET", "/v1/projects/notes/chat", nil); !strings.Contains(log, m1+" owner") || !strings.Contains(log, "[2 images, shown in the UI]") {
		t.Errorf("chat log:\n%s", log)
	}

	// capturing the message writes its text alone, exactly as before
	th.mu.Lock()
	stw := th.st.Stewards[0].Name
	th.mu.Unlock()
	if _, err := th.Capture(stw, []string{m1}, nil, "with-images", nil); err != nil {
		t.Fatal(err)
	}
	entry, _ := os.ReadFile(filepath.Join(root, "intent-kit/intent/log/I-T001-with-images.md"))
	if !strings.Contains(string(entry), "-->\n"+words+"\n") || strings.Contains(strings.ToLower(strings.Replace(string(entry), words, "", 1)), "image") {
		t.Errorf("entry:\n%s", entry)
	}
}

func kinds(blocks []map[string]any) []any {
	var out []any
	for _, b := range blocks {
		out = append(out, b["type"])
	}
	return out
}

func getPage(t *testing.T, th *testHub, path string) string {
	resp, err := http.Get(th.URL() + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return string(data)
}

func TestChatImageOnly(t *testing.T) {
	th, _ := newImageHub(t)
	m1 := strings.Fields(th.must("POST", "/v1/chat", map[string]any{"project": "notes", "images": []string{dataURL(halves(green, red))}}))[0]
	if r := th.waitReply(m1); !strings.Contains(r, "green on the left and red on the right") {
		t.Fatalf("reply: %s", r)
	}
	if txt := fmt.Sprint(th.turns()[0][0]["text"]); !strings.Contains(txt, "Message "+m1+" from the owner:\n[no text, only 1 image") {
		t.Errorf("turn text: %q", txt)
	}
	th.mu.Lock()
	stw, text := th.st.Stewards[0].Name, th.st.chat(m1).Text
	th.mu.Unlock()
	if text != "" {
		t.Errorf("stored text %q", text)
	}
	if _, err := th.Capture(stw, []string{m1}, nil, "only-image", nil); err == nil || !strings.Contains(err.Error(), "no text") {
		t.Errorf("an image-only message was captured: %v", err)
	}
}

func TestChatImagesRefused(t *testing.T) {
	th, _ := newImageHub(t)
	ok := dataURL(halves(red, blue))
	big := append(halves(red, blue), make([]byte, maxChatImageBytes)...)
	for _, c := range []struct {
		name   string
		images []string
		want   string
	}{
		{"too large", []string{dataURL(big)}, "over the limit of 10.0 MB"},
		{"not an image", []string{dataURL([]byte("just some text, not a picture"))}, "isn't a PNG, JPEG, GIF or WebP image"},
		{"a BMP", []string{dataURL(append([]byte("BM"), make([]byte, 60)...))}, "isn't a PNG, JPEG, GIF or WebP image"},
		{"too many", []string{ok, ok, ok, ok, ok}, "at most 4 images"},
		{"not base64", []string{"data:image/png;base64,%%%"}, "isn't valid base64"},
	} {
		code, text := th.call("POST", "/v1/chat", map[string]any{"project": "notes", "text": "look", "images": c.images}, "")
		if code != 400 || !strings.Contains(text, c.want) {
			t.Errorf("%s: %d %s", c.name, code, text)
		}
	}
	th.mu.Lock()
	n := len(th.st.Chat)
	th.mu.Unlock()
	if n != 0 {
		t.Errorf("%d messages were kept from refused sends", n)
	}
	if ents, _ := os.ReadDir(filepath.Join(th.cfg.Dir, "chat-images")); len(ents) != 0 {
		t.Errorf("images were kept from refused sends: %d", len(ents))
	}
	// only the owner sends: not a worker, not the steward
	th.mu.Lock()
	s := th.stewardFor(th.st.Projects[0])
	tok := s.Token
	th.mu.Unlock()
	if code, _ := th.call("POST", "/v1/chat", map[string]any{"project": "notes", "images": []string{ok}}, tok); code != 403 {
		t.Errorf("the steward's token sent a chat message: %d", code)
	}
}

// The UI's form posts the pasted images as files, with the text, in one multipart request.
func TestUIChatWithImages(t *testing.T) {
	th, _ := newImageHub(t)
	post := func(text string, files ...[]byte) *http.Response {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		w.WriteField("project", "notes")
		w.WriteField("back", "/chat/notes")
		w.WriteField("text", text)
		for i, f := range files {
			part, _ := w.CreateFormFile("image", fmt.Sprintf("pasted-%d.png", i))
			part.Write(f)
		}
		w.Close()
		req, _ := http.NewRequest("POST", th.URL()+"/ui/chat", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.AddCookie(&http.Cookie{Name: ownerCookie, Value: th.OwnerToken()})
		cl := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := cl.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}
	resp := post("Two of them,\r\nplease.", halves(red, blue), halves(blue, red))
	if loc := resp.Header.Get("Location"); resp.StatusCode != http.StatusSeeOther || loc != "/chat/notes" {
		t.Fatalf("post: %d %s", resp.StatusCode, loc)
	}
	th.mu.Lock()
	m := *th.st.Chat[0]
	th.mu.Unlock()
	if m.Text != "Two of them,\nplease." || len(m.Images) != 2 {
		t.Fatalf("stored: %q, %d images", m.Text, len(m.Images))
	}
	if r := th.waitReply(m.ID); !strings.Contains(r, "red on the left and blue on the right; then blue on the left and red on the right") {
		t.Errorf("reply: %s", r)
	}
	// refused: the reason comes back, and nothing is kept
	resp = post("", []byte("GIF? no"))
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "err=") || !strings.Contains(loc, "PNG") {
		t.Errorf("refusal: %s", loc)
	}
	th.mu.Lock()
	n := len(th.st.Chat)
	th.mu.Unlock()
	if n != 2 { // the message and the steward's reply
		t.Errorf("%d messages", n)
	}
}

// The chat page's limits are the hub's.
func TestChatPageLimits(t *testing.T) {
	data, err := uiFiles.ReadFile("ui/chat.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	for _, want := range []string{fmt.Sprintf(`data-max-bytes="%d"`, maxChatImageBytes), fmt.Sprintf(`data-max-count="%d"`, maxChatImages),
		fmt.Sprintf("up to %d MB each", maxChatImageBytes>>20), fmt.Sprintf("up to %d KB each", maxChatTextBytes>>10),
		fmt.Sprintf("data-max-text-bytes=\"%d\"", maxChatTextBytes), fmt.Sprintf("%d per message", maxChatImages)} {
		if !strings.Contains(page, want) {
			t.Errorf("chat.html lacks %s", want)
		}
	}
	for t2 := range chatImageExt {
		if !regexp.MustCompile(`accept="[^"]*` + regexp.QuoteMeta(t2)).MatchString(page) {
			t.Errorf("the file picker doesn't accept %s", t2)
		}
	}
}

// .txt and .md files attach like images and reach the steward as text.
func TestChatTextFiles(t *testing.T) {
	th, _ := newImageHub(t)
	notes := []byte("# Notes\nthe owner's own words\n")
	if _, err := th.Chat("notes", "see the file", ImageUpload{Name: `C:\docs\plan.md`, Data: notes}, ImageUpload{Name: "a.txt", Data: []byte("plain")}); err != nil {
		t.Fatal(err)
	}
	th.mu.Lock()
	m := th.st.Chat[0]
	th.mu.Unlock()
	if len(m.Images) != 2 || !m.Images[0].IsText() || m.Images[0].Name != "plan.md" || m.Images[0].File != "1.md" || m.Images[1].File != "2.txt" {
		t.Fatalf("stored: %+v", m.Images)
	}
	if got := imagesNote(m.Images); got != "2 text files" {
		t.Errorf("note: %q", got)
	}
	blocks := th.imageBlocks(m)
	if len(blocks) != 3 || !strings.Contains(blocks[1]["text"].(string), "the owner's own words") || !strings.Contains(blocks[1]["text"].(string), `name="plan.md"`) {
		t.Errorf("blocks: %v", blocks)
	}
	// refusals: wrong type, too large, binary content, nameless text
	for name, up := range map[string]ImageUpload{
		"a zip":   {Name: "x.zip", Data: []byte("PK\x03\x04 stuff")},
		"an exe":  {Name: "x.exe", Data: []byte("MZ stuff")},
		"too big": {Name: "big.txt", Data: bytes.Repeat([]byte("a"), maxChatTextBytes+1)},
		"binary":  {Name: "b.txt", Data: []byte("a\x00b")},
		"no name": {Data: []byte("plain text")},
	} {
		if err := checkImages([]ImageUpload{up}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
