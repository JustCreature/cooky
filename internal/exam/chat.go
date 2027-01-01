package exam

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// chatIDs are the Telegram ids of Alex and Kim.
var chatIDs = []int64{1, 2}

const mostWaiting = 3 * time.Minute // for an answer in the chat

// chat plays Telegram, so that a message goes the same way as a real one, with its photos.
type chat struct {
	mu     sync.Mutex
	inbox  []with
	others []string // messages to somebody else than the person who writes
	sent   chan string
}

func newChat() *chat { return &chat{sent: make(chan string, 100)} }

func (c *chat) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet { // a file
		if text, known := packages[path.Base(r.URL.Path)]; known {
			_, _ = w.Write(picture(text))
			return
		}
		http.NotFound(w, r)
		return
	}
	var in struct {
		Offset int    `json:"offset"`
		FileID string `json:"file_id"`
		ChatID int64  `json:"chat_id"`
		Text   string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	var result any = with{}
	switch path.Base(r.URL.Path) {
	case "getFile":
		result = with{"file_path": "photos/" + in.FileID}
	case "sendMessage":
		if in.ChatID == chatIDs[0] {
			c.sent <- in.Text
			break
		}
		c.mu.Lock()
		c.others = append(c.others, in.Text)
		c.mu.Unlock()
	case "getUpdates":
		time.Sleep(20 * time.Millisecond) // a very short long poll
		c.mu.Lock()
		result = append([]with{}, c.inbox[min(max(0, in.Offset-1), len(c.inbox)):]...)
		c.mu.Unlock()
	}
	_ = json.NewEncoder(w).Encode(with{"ok": true, "result": result})
}

func (c *chat) toOthers() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.others)
}

// write sends messages of Alex to the chat, and returns the answer.
func (c *chat) write(ctx context.Context, text string, photos []string) (string, error) {
	messages := []with{{"text": text}}
	if len(photos) > 0 {
		messages = nil
		for i, name := range photos {
			m := with{"photo": []with{{"file_id": name}}, "media_group_id": "album"}
			if i == 0 {
				m["caption"] = text
			}
			messages = append(messages, m)
		}
	}
	c.mu.Lock()
	for _, m := range messages {
		m["from"], m["chat"] = with{"id": chatIDs[0], "first_name": "Alex"}, with{"id": chatIDs[0], "type": "private"}
		c.inbox = append(c.inbox, with{"update_id": len(c.inbox) + 1, "message": m})
	}
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, mostWaiting)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return "", errors.New("the chat has not answered")
		case answer := <-c.sent:
			if strings.HasPrefix(answer, "Writing the recipe") { // it only says that this takes a minute
				continue
			}
			if strings.HasPrefix(answer, "Sorry, that did not work") {
				return "", errors.New(answer)
			}
			return answer, nil
		}
	}
}

// packages are photos, and what is written on them. They are drawn, because real photos would show somebody's kitchen.
var packages = map[string][]string{
	"biscuits": {
		"CRUNCHY OAT BISCUITS", "with real butter", "", "Net weight 200 g", "", "Nutrition per 100 g", "Energy 1968 kJ / 470 kcal", "Fat 20 g", "Carbohydrate 62 g",
		"Fibre 6 g", "Protein 8 g", "Salt 0.8 g",
	},
}

// picture draws the lines of a package.
func picture(lines []string) []byte {
	const size, step, margin = 44, 66, 60
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		panic(err) // it is a part of the program
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 760, 2*margin+step*len(lines)))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{250, 236, 205, 255}), image.Point{}, draw.Src)
	pen := font.Drawer{Dst: img, Src: image.NewUniform(color.RGBA{70, 35, 15, 255}), Face: face}
	for i, line := range lines {
		pen.Dot = fixed.P(margin, margin+size+i*step)
		pen.DrawString(line)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// write sends something to the chat, as if Alex had written it, and returns the answer.
func (k *Kitchen) write(text string, photos []string) (string, error) {
	if at := slices.IndexFunc(photos, func(name string) bool { return packages[name] == nil }); at >= 0 {
		return "", fmt.Errorf("there is no photo %q", photos[at])
	}
	k.now = k.now.Add(moment)
	k.talk.Do(func() { go k.run(k.ctx) })
	return k.chat.write(k.ctx, text, photos)
}
