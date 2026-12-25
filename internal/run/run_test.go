package run

import "testing"

func TestHideCredentials(t *testing.T) {
	for text, want := range map[string]string{
		"https://me:tok123@git.example.org/me/state":            "https://git.example.org/me/state",
		"https://tok123@github.com/me/state":                    "https://github.com/me/state",
		"HTTP://me:tok@123@git.example.org:8080/me/state":       "HTTP://git.example.org:8080/me/state",
		"could not read Password for 'https://tok123@a.org': x": "could not read Password for 'https://a.org': x",
		"https://a.org/x and https://me:tok123@b.org/y":         "https://a.org/x and https://b.org/y",
		"ssh://git@git.example.org/me/state":                    "ssh://git@git.example.org/me/state",
		"ssh://me:hunter2@git.example.org:2222/me/state":        "ssh://me@git.example.org:2222/me/state",
		"ssh://git.example.org:2222/me/state":                   "ssh://git.example.org:2222/me/state",
		"git@git.example.org:me/state":                          "git@git.example.org:me/state",
		"https://git.example.org/@me/state":                     "https://git.example.org/@me/state",
	} {
		if got := HideCredentials(text); got != want {
			t.Errorf("HideCredentials(%q) = %q, want %q", text, got, want)
		}
	}
}
