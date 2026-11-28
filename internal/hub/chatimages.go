package hub

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"strings"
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
	maxChatImageBytes = 10 << 20 // per image
	maxChatImages     = 4        // per message
)

// chatImageExt is each type the chat takes, with the file extension it is kept under.
var chatImageExt = map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp"}

// ChatImage is one image attached to a chat message, kept in the hub's data folder.
type ChatImage struct {
	File string // the file's name in the message's folder: 1.png
	Type string // image/png, image/jpeg, image/gif or image/webp
	Size int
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
		return refuse(400, "a message can carry at most %d images; this one has %d", maxChatImages, len(ups))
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
		case len(u.Data) > maxChatImageBytes:
			probs = append(probs, fmt.Sprintf("%s is %s, over the limit of %s", name, sizeText(len(u.Data)), sizeText(maxChatImageBytes)))
		case imageType(u.Data) == "":
			probs = append(probs, fmt.Sprintf("%s isn't a PNG, JPEG, GIF or WebP image (it looks like %s)", name, http.DetectContentType(u.Data)))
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
	n := "image"
	if len(m.Images) > 1 {
		n = fmt.Sprintf("%d images", len(m.Images))
	}
	blocks := []map[string]any{{"type": "text", "text": wrapHub(fmt.Sprintf("The owner attached %s to message %s:", n, m.ID))}}
	for _, img := range m.Images {
		data, err := os.ReadFile(dataPath(h.chatImageDir(m.ID), img.File))
		if err != nil {
			blocks = append(blocks, map[string]any{"type": "text", "text": wrapHub(fmt.Sprintf("(%s of %s can't be read: %v)", img.File, m.ID, err))})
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
	w.Header().Set("Content-Type", img.Type)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(data)
}

// imagesNote is how a message's images show in text: in the chat log and the steward's inbox.
func imagesNote(imgs []ChatImage) string {
	switch len(imgs) {
	case 0:
		return ""
	case 1:
		return "1 image"
	}
	return fmt.Sprintf("%d images", len(imgs))
}
