package hub

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Images in the steward chat (R-A4XN). The owner can attach images to a chat message, from
// the UI's text box (pasted) or with `imgr chat --image`. The hub keeps each image as a file
// in its own data folder, next to the message (chat-images/M-5/1.png), never in a project's
// repository, and sends them to the steward with the message as image content blocks. The
// message's text is still stored exactly as typed, and an intent entry is still written from
// the text alone (R-PMNJ).

// The limits. The installed Claude Code (2.1.332) took a 14.5 MB PNG, and four 10 MB PNGs in
// one message, through --input-format stream-json, shrinking them itself before they reach
// the model; these limits stay well inside what was tried.
const (
	maxChatImageBytes = 10 << 20  // per image
	maxChatImages     = 4         // per message (images and text files together)
	maxChatTextBytes  = 256 << 10 // per .txt or .md file: it goes into the steward's turn as text
)

// chatTextExt is each text file extension the chat takes, with its type.
var chatTextExt = map[string]string{".txt": "text/plain", ".md": "text/markdown"}

// textType is the type of a .txt or .md file the chat takes (by its name, the content being
// checked for text), or "" if it isn't one.
func textType(name string) string {
	return chatTextExt[strings.ToLower(filepath.Ext(name))]
}

// IsText says (exported for the chat page's template) whether the attachment is a text file rather than an image.
func (c ChatImage) IsText() bool { return strings.HasPrefix(c.Type, "text/") }

// chatImageExt is each type the chat takes, with the file extension it is kept under.
var chatImageExt = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp"}

// ChatImage is one image attached to a chat message, kept in the hub's data folder.
type ChatImage struct {
	File string // the file's name in the message's folder: 1.png
	Type string // image/png, image/jpeg, image/gif, image/webp, text/plain or text/markdown
	Size int
	Name string `json:",omitempty"` // the file's name as the owner had it (kept for text files)
}

// ImageUpload is an image the owner attaches to a message, before it is kept.
type ImageUpload struct {
	Name string // what the owner calls it (a file name), for messages; may be empty
	Data []byte
}

// imageType is the image's type, read from its first bytes rather than from what the sender
// said, or "" if it isn't one the chat takes.
func imageType(data []byte) string {
	t := http.DetectContentType(data)
	if _, ok := chatImageExt[t]; ok {
		return t
	}
	return ""
}

// checkImages says why the images can't be sent, if they can't. Every image is checked, so
// the owner hears about each one that is refused, not only the first.
func checkImages(ups []ImageUpload) error {
	if len(ups) > maxChatImages {
		return refuse(400, "a message can carry at most %d images or files; this one has %d", maxChatImages, len(ups))
	}
	var probs []string
	for i, u := range ups {
		name := u.Name
		if name == "" {
			name = fmt.Sprintf("image %d", i+1)
		}
		switch {
		case len(u.Data) == 0:
			probs = append(probs, name+" is empty")
		case imageType(u.Data) != "":
			if len(u.Data) > maxChatImageBytes {
				probs = append(probs, fmt.Sprintf("%s is %s, over the limit of %s", name, sizeText(len(u.Data)), sizeText(maxChatImageBytes)))
			}
		case textType(u.Name) != "":
			switch {
			case len(u.Data) > maxChatTextBytes:
				probs = append(probs, fmt.Sprintf("%s is %s, over the limit of %s for a text file", name, sizeText(len(u.Data)), sizeText(maxChatTextBytes)))
			case !utf8.Valid(u.Data) || bytes.IndexByte(u.Data, 0) >= 0:
				probs = append(probs, name+" isn't a text file (it isn't UTF-8 text)")
			}
		case len(u.Data) > maxChatImageBytes:
			probs = append(probs, fmt.Sprintf("%s is %s, over the limit of %s", name, sizeText(len(u.Data)), sizeText(maxChatImageBytes)))
		default:
			probs = append(probs, fmt.Sprintf("%s isn't a PNG, JPEG, GIF or WebP image or a .txt or .md file (it looks like %s)", name, http.DetectContentType(u.Data)))
		}
	}
	if len(probs) > 0 {
		return refuse(400, "nothing was sent: %s", strings.Join(probs, "; "))
	}
	return nil
}

func sizeText(n int) string {
	if n >= 1<<20 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)/1024)
}

// parseImageList reads the API's "images" field: each a data URL (data:image/png;base64,...)
// or plain base64. The declared type is ignored; checkImages reads the bytes.
func parseImageList(list []string) ([]ImageUpload, error) {
	var ups []ImageUpload
	for i, s := range list {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "data:") {
			head, rest, ok := strings.Cut(s, ",")
			if !ok || !strings.HasSuffix(head, ";base64") {
				return nil, refuse(400, "image %d isn't a base64 data URL", i+1)
			}
			s = rest
		}
		data, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, refuse(400, "image %d isn't valid base64", i+1)
		}
		ups = append(ups, ImageUpload{Data: data})
	}
	return ups, nil
}

// chatImageDir is the folder a message's images are kept in.
func (h *Hub) chatImageDir(msgID string) string { return dataPath(h.cfg.Dir, "chat-images", msgID) }

// saveChatImages writes a message's images to its folder. A folder left from a hub state that
// was lost (message numbers start again) is cleared first.
func (h *Hub) saveChatImages(msgID string, ups []ImageUpload) ([]ChatImage, error) {
	if len(ups) == 0 {
		return nil, nil
	}
	dir := h.chatImageDir(msgID)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	var out []ChatImage
	for i, u := range ups {
		t := imageType(u.Data)
		img := ChatImage{File: fmt.Sprintf("%d.%s", i+1, chatImageExt[t]), Type: t, Size: len(u.Data)}
		if t == "" { // a text file (checkImages let nothing else through)
			ext := strings.ToLower(filepath.Ext(u.Name))
			img = ChatImage{File: fmt.Sprintf("%d%s", i+1, ext), Type: chatTextExt[ext], Size: len(u.Data), Name: cleanFileName(u.Name)}
		}
		if err := os.WriteFile(dataPath(dir, img.File), u.Data, 0o600); err != nil {
			_ = os.RemoveAll(dir)
			return nil, err
		}
		out = append(out, img)
	}
	return out, nil
}

// removeChatImages deletes a message's images. Whatever deletes a chat message from the hub's
// state calls it, so the images go with the message (R-25QW).
func (h *Hub) removeChatImages(msgID string) { _ = os.RemoveAll(h.chatImageDir(msgID)) }

// imageBlocks are the content blocks that carry a message's images to the steward. An image
// that can't be read any more is named in a text block instead, so the steward knows.
func (h *Hub) imageBlocks(m *ChatMessage) []map[string]any {
	if len(m.Images) == 0 {
		return nil
	}
	blocks := []map[string]any{{"type": "text", "text": wrapHub(fmt.Sprintf("The owner attached %s to message %s:", imagesNote(m.Images), m.ID))}}
	for _, img := range m.Images {
		data, err := os.ReadFile(dataPath(h.chatImageDir(m.ID), img.File))
		if err != nil {
			blocks = append(blocks, map[string]any{"type": "text", "text": wrapHub(fmt.Sprintf("(%s of %s can't be read: %v)", img.File, m.ID, err))})
			continue
		}
		if img.IsText() {
			blocks = append(blocks, map[string]any{"type": "text", "text": fmt.Sprintf("<attached-file name=%q message=%q>\n%s\n</attached-file>", img.Name, m.ID, data)})
			continue
		}
		blocks = append(blocks, map[string]any{"type": "image", "source": map[string]any{
			"type": "base64", "media_type": img.Type, "data": base64.StdEncoding.EncodeToString(data)}})
	}
	return blocks
}

// serveChatImage serves one image of a chat message to the UI: GET /chat-images/{id}/{file}.
// Only the files the message lists are served, so no other path in the data folder can be.
func (h *Hub) serveChatImage(w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	h.mu.Lock()
	var img *ChatImage
	if m := h.st.chat(id); m != nil {
		for i := range m.Images {
			if m.Images[i].File == file {
				img = &m.Images[i]
				id = m.ID
			}
		}
	}
	h.mu.Unlock()
	if img == nil {
		http.NotFound(w, r)
		return
	}
	data, err := os.ReadFile(dataPath(h.chatImageDir(id), img.File))
	if err != nil {
		http.Error(w, "the image is gone from the hub's data folder", http.StatusNotFound)
		return
	}
	if img.IsText() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8") // never as markup, whatever the name
	} else {
		w.Header().Set("Content-Type", img.Type)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

// imagesNote is how a message's attachments show in text: in the chat log and the steward's inbox.
func imagesNote(imgs []ChatImage) string {
	var ni, nt int
	for _, c := range imgs {
		if c.IsText() {
			nt++
		} else {
			ni++
		}
	}
	var parts []string
	if ni > 0 {
		parts = append(parts, plural(ni, "image", "images"))
	}
	if nt > 0 {
		parts = append(parts, plural(nt, "text file", "text files"))
	}
	return strings.Join(parts, " and ")
}

// cleanFileName is the last part of a file name, without anything that could pass for a path
// or markup, for showing the file back.
func cleanFileName(n string) string {
	n = strings.ReplaceAll(n, "\\", "/")
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == '<' || r == '>' || r == '"' {
			return -1
		}
		return r
	}, n)
	if r := []rune(n); len(r) > 100 {
		n = string(r[:100]) // by characters, so a name is never cut inside one
	}
	return n
}
