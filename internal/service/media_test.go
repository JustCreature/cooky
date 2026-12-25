package service

import "testing"

func TestFindLink(t *testing.T) {
	const (
		video = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
		reel  = "https://www.instagram.com/reel/Cx_1-a/"
	)
	for text, want := range map[string][2]string{
		"https://youtu.be/dQw4w9WgXcQ?si=x":                           {video, ""},
		"Watch this (https://youtu.be/dQw4w9WgXcQ)!":                  {video, "Watch this ()!"},
		"Tonight: https://www.instagram.com/reel/Cx_1-a/.":            {reel, "Tonight: ."},
		"https://www.instagram.com/reel/Cx_1-a, please":               {reel, ", please"},
		"Have you seen https://www.youtube.com/watch?v=dQw4w9WgXcQ?!": {video, "Have you seen ?!"},
		`She said "https://youtu.be/dQw4w9WgXcQ"`:                     {video, `She said ""`},
		"„https://youtu.be/dQw4w9WgXcQ“ klingt gut":                   {video, "„“ klingt gut"},
		"[ramen](https://youtu.be/dQw4w9WgXcQ)":                       {video, "[ramen]()"},
		"<https://youtu.be/dQw4w9WgXcQ>":                              {video, ""},
		"https://youtu.be/abcdefghi-_.":                               {"https://www.youtube.com/watch?v=abcdefghi-_", ""},
		"https://example.com/a, https://youtu.be/dQw4w9WgXcQ":         {video, "https://example.com/a,"},
		"See https://example.com/reel/abc/.":                          {"", "See https://example.com/reel/abc/."},
		"no link":                                                     {"", "no link"},
	} {
		if link, rest := FindLink(text); link != want[0] || rest != want[1] {
			t.Errorf("%s = %q %q, want %q", text, link, rest, want)
		}
	}
}
