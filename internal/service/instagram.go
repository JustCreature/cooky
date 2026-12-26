package service

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// instagram knows the posts and stories of the exports that lie in the folder with the memories. An export is what
// Instagram offers as "Download your information" in the format JSON: files with captions and dates, and the pictures.
type instagram struct {
	posts map[string]post // by the path of the file that stands for the post, in the export and in our folder
	parts map[string]bool // other files of posts
	roots []string        // folders of the exports, with a slash at the end
	zone  *time.Location
}

type post struct {
	caption string
	date    string // YYYY-MM-DD
	picture bool   // the file is a picture that we can read
}

const activity = "your_instagram_activity"

// Older exports keep the descriptions in "content" instead. Profile pictures, archived and deleted posts have lists of
// their own there, which look the same. Nobody asked for those.
var (
	postList  = regexp.MustCompile(`^(.*/)?(` + activity + `/media|content)/(posts|stories|reels)(_\d+)?\.json$`)
	postMedia = regexp.MustCompile(`(^|/)media/[a-z_]+/`)
	// exportFolder is for an export without a folder of its own, right next to other memories.
	exportFolder = regexp.MustCompile(`^((ads|apps|logged|personal|security|your)_[a-z_]+|connections|files|preferences)/`)
)

// isPostList reports whether a file describes posts or stories. Messages and everything else are nobody's business.
func isPostList(name string) bool { return postList.MatchString(filepath.ToSlash(name)) }

// add reads a file for which isPostList is true.
func (g *instagram) add(name string, data []byte) error {
	var content any
	if err := json.Unmarshal(data, &content); err != nil {
		return err
	}
	root := postList.FindStringSubmatch(filepath.ToSlash(name))[1]
	if !slices.Contains(g.roots, root) {
		g.roots = append(g.roots, root)
	}
	g.collect(root, content)
	return nil
}

// collect finds the posts anywhere in the file, because the names around them differ between posts, stories and
// reels, and change from time to time.
func (g *instagram) collect(root string, node any) {
	switch node := node.(type) {
	case []any:
		for _, child := range node {
			g.collect(root, child)
		}
	case map[string]any:
		if g.addPost(root, node) {
			return
		}
		for _, child := range node {
			g.collect(root, child)
		}
	}
}

// addPost keeps a post, which has a list of media, or a story, which is a medium itself.
func (g *instagram) addPost(root string, node map[string]any) bool {
	media, _ := node["media"].([]any)
	if len(media) == 0 {
		media = []any{node}
	}
	var files []string
	var taken int64
	caption := textOf(node, "title")
	for _, item := range media {
		medium, _ := item.(map[string]any)
		if file := textOf(medium, "uri"); file != "" {
			files = append(files, file)
			if caption == "" {
				caption = textOf(medium, "title")
			}
			if taken == 0 {
				taken = max(numberOf(node, "creation_timestamp"), numberOf(medium, "creation_timestamp"))
			}
		}
	}
	if len(files) == 0 {
		return false
	}
	p := post{caption: strings.TrimSpace(caption)}
	if taken > 0 {
		p.date = time.Unix(taken, 0).In(g.zone).Format(time.DateOnly)
	}
	face := 0 // the first picture stands for the post, or the first file when there are only videos
	for _, usable := range []func(string) bool{isPicture, isHEIC} {
		if at := slices.IndexFunc(files, usable); at >= 0 {
			face, p.picture = at, true
			break
		}
	}
	for i, file := range files {
		// With the folder, two exports cannot be confused. Without it, a file is found in another part of the same export.
		for _, name := range []string{root + file, file} {
			if i != face {
				g.parts[name] = true
				continue
			}
			g.posts[name] = p
			if isHEIC(name) { // somebody may convert it
				g.posts[strings.TrimSuffix(name, filepath.Ext(name))+".jpg"] = p
			}
		}
	}
	return true
}

// find returns the post that a file stands for. The file is foreign when it belongs to an export but is no memory,
// for example a photo from a message, a profile picture, or the second picture of a post.
func (g *instagram) find(name string) (p post, found, foreign bool) {
	name = filepath.ToSlash(name)
	for rest, more := name, true; more; _, rest, more = strings.Cut(rest, "/") { // the export can lie in any folder
		if p, found = g.posts[rest]; found {
			return p, true, false
		}
		if g.parts[rest] {
			return p, false, true
		}
	}
	if strings.HasPrefix(name, activity+"/") || strings.Contains(name, "/"+activity+"/") {
		return p, false, true
	}
	// Large exports come in several parts, and only one of them has the descriptions.
	if len(g.roots) > 0 && postMedia.MatchString(name) {
		return p, false, true
	}
	return p, false, slices.ContainsFunc(g.roots, func(root string) bool {
		if root == "" {
			return exportFolder.MatchString(name)
		}
		return strings.HasPrefix(name, root)
	})
}

func textOf(node map[string]any, key string) string {
	text, _ := node[key].(string)
	return repaired(text)
}

func numberOf(node map[string]any, key string) int64 {
	number, _ := node[key].(float64)
	return int64(number)
}

// repaired fixes texts of the exports: every byte of "ü" or of an emoji arrives as a character of its own.
func repaired(text string) string {
	raw := make([]byte, 0, len(text))
	for _, r := range text {
		if r > 0xFF {
			return text
		}
		raw = append(raw, byte(r)) //nolint:gosec // checked above
	}
	if !utf8.Valid(raw) {
		return text
	}
	return string(raw)
}

func isPicture(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return true
	}
	return false
}

// isHEIC reports whether a file is a photo in the format of iPhones, which Go cannot read.
func isHEIC(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".heic" || ext == ".heif"
}
