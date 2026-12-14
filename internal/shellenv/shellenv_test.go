package shellenv

import (
	"slices"
	"testing"
)

func TestParseTakesTheEnvironmentBetweenTheMarkers(t *testing.T) {
	out := []byte("Last login: today\nwelcome FOO=noise\x00\n" +
		"MARK" + "PATH=/bin\x00MULTI=one\ntwo\x00SHLVL=2\x00_=/usr/bin/env\x00PWD=/x\x00OLDPWD=/y\x00EMPTY=\x00" +
		"MARK" + "LOGOUT=printed by .zlogout\x00")
	env, err := Parse(out, "MARK", "zsh")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"PATH=/bin", "MULTI=one\ntwo", "EMPTY="}
	if !slices.Equal(env, want) {
		t.Errorf("Parse = %q, want %q", env, want)
	}
}

func TestParseFailsWithNoMarkerOrNoEnvironment(t *testing.T) {
	for _, out := range []string{"PATH=/bin\x00", "noiseMARK", "MARKPATH=/bin\x00", "MARKSHLVL=1\x00MARK"} {
		if env, err := Parse([]byte(out), "MARK", "zsh"); err == nil {
			t.Errorf("Parse(%q) = %q, want an error", out, env)
		}
	}
}
