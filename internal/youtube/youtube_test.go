package youtube

import "testing"

func TestVideoID(t *testing.T) {
	const want = "dQw4w9WgXcQ"
	for link, id := range map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s":     want,
		"https://m.youtube.com/watch?app=desktop&v=dQw4w9WgXcQ": want,
		"https://youtu.be/dQw4w9WgXcQ?si=abc":                   want,
		"https://youtube.com/shorts/dQw4w9WgXcQ":                want,
		"https://www.youtube.com/live/dQw4w9WgXcQ/":             want,
		"https://www.youtube.com/@channel":                      "",
		"https://www.youtube.com/shorts/":                       "",
		"https://youtu.be/../../etc":                            "",
		"https://evil.example/watch?v=dQw4w9WgXcQ":              "",
		"https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ":  "",
	} {
		if got := VideoID(link); got != id {
			t.Errorf("%s = %q, want %q", link, got, id)
		}
	}
}
