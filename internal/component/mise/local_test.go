package mise

import (
	"strings"
	"testing"
)

func TestDisableAddsToAListKeepingTheRestOfTheLine(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"no file", "", "[settings]\ndisable_tools = [\"node\"]\n"},
		{"no settings table", "# mine\n[tools]\ngo = \"1.23\"\n", "# mine\n[tools]\ngo = \"1.23\"\n\n[settings]\ndisable_tools = [\"node\"]\n"},
		{"a settings table without the setting", "[settings]\nexperimental = true\n[tools]\n", "[settings]\ndisable_tools = [\"node\"]\nexperimental = true\n[tools]\n"},
		{"a list", "[settings]\ndisable_tools = ['go', \"zig\"] # mine\n", "[settings]\ndisable_tools = ['go', \"zig\", \"node\"] # mine\n"},
		{"an empty list", "[settings]\ndisable_tools = []\n", "[settings]\ndisable_tools = [\"node\"]\n"},
		{"a trailing comma", "[settings]\ndisable_tools = [\"go\",]\n", "[settings]\ndisable_tools = [\"go\", \"node\"]\n"},
		{"a header with a comment", "[settings] # s\n", "[settings] # s\ndisable_tools = [\"node\"]\n"},
		{"trailing space", "[settings]\ndisable_tools = [\"go\"]  \n", "[settings]\ndisable_tools = [\"go\", \"node\"]  \n"},
		{"a CRLF line", "[settings]\r\n  disable_tools = [\"go\"]\r\n", "[settings]\r\n  disable_tools = [\"go\", \"node\"]\r\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed, why := disable(tc.text, "node")
			if why != "" || !changed || got != tc.want {
				t.Errorf("disable(%q) = %q, %v, %q; want %q", tc.text, got, changed, why, tc.want)
			}
		})
	}
}

func TestDisableLeavesATextThatDisablesTheToolAlready(t *testing.T) {
	text := "[settings]\ndisable_tools = [\"node\"]\n"
	if got, changed, why := disable(text, "node"); got != text || changed || why != "" {
		t.Errorf("disable = %q, %v, %q", got, changed, why)
	}
}

func TestDisableRefusesWhatIsNotOneSimpleLine(t *testing.T) {
	for _, tc := range []struct{ name, text, why string }{
		{"spanning lines", "[settings]\ndisable_tools = [\n  \"go\",\n]\n", "line 2 sets disable_tools over more than one line"},
		{"a dotted key", "settings.disable_tools = [\"go\"]\n", "line 1 sets disable_tools with a dotted key outside [settings]"},
		{"an inline table", "settings = { disable_tools = [\"go\"] }\n", "line 1 sets settings outside a [settings] table"},
		{"another top-level setting", "settings.experimental = true\n", "line 1 sets settings outside a [settings] table"},
		{"not a list of names", "[settings]\ndisable_tools = \"go\"\n", "line 2 sets disable_tools to something other than a list of names"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed, why := disable(tc.text, "node")
			if why != tc.why || changed || got != tc.text {
				t.Errorf("disable = %q, %v, %q; want why %q", got, changed, why, tc.why)
			}
		})
	}
}

func TestDisabledListsAndDropsTools(t *testing.T) {
	for _, tc := range []struct{ name, text, names, want string }{
		{"none", "[tools]\nnode = \"22\"\n", "", "[tools]\nnode = \"22\"\n"},
		{"the only one", "[settings]\ndisable_tools = [\"node\"] # mine\n", "node", "[settings]\ndisable_tools = [] # mine\n"},
		{"the first", "[settings]\ndisable_tools = ['node', \"go\"]\n", "node go", "[settings]\ndisable_tools = [\"go\"]\n"},
		{"the last", "[settings]\ndisable_tools = [\"go\", \"node\"]\nx = 1\n", "go node", "[settings]\ndisable_tools = [\"go\"]\nx = 1\n"},
		{"twice", "[settings]\ndisable_tools = [\"node\", \"go\", \"node\"]\n", "node go node", "[settings]\ndisable_tools = [\"go\"]\n"},
		{"over lines", "[settings]\ndisable_tools = [ # off\n  \"go\", # \"not\"\n  \"node\",\n]\nx = 1\n", "go node", "[settings]\ndisable_tools = [ # off\n  \"go\", # \"not\"\n  \n]\nx = 1\n"},
		{"a comma on the next line", "[settings]\ndisable_tools = [\n\"node\" # old\n, \"go\"\n]\n", "node go", "[settings]\ndisable_tools = [\n# old\n \"go\"\n]\n"},
		{"a dotted key", "settings.disable_tools = [\"node\", \"go\"]\n", "node go", "settings.disable_tools = [\"go\"]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			names, got, why := disabled(tc.text, []string{"node"})
			if why != "" || strings.Join(names, " ") != tc.names || got != tc.want {
				t.Errorf("disabled = %q, %q, %q; want %q", names, got, why, tc.want)
			}
		})
	}
	for _, text := range []string{"settings = { disable_tools = [\"go\"] }\n", "[settings]\ndisable_tools = \"go\"\n"} {
		if _, got, why := disabled(text, []string{"go"}); why == "" || got != text {
			t.Errorf("%q: got %q, %q", text, got, why)
		}
	}
}

func TestEntriesSkipTheLinesAValueSpans(t *testing.T) {
	text := "[env]\nX = \"\"\"\n[settings]\ndisable_tools = [\"a\"]\n\"\"\"\n[settings]\ndisable_tools = [\n  \"go\",\n]\n"
	if names, _, why := disabled(text, nil); len(names) != 1 || names[0] != "go" || why != "" {
		t.Errorf("disabled %q, %q", names, why)
	}
	if _, _, why := disable(text, "node"); why != "line 7 sets disable_tools over more than one line" {
		t.Errorf("why %q", why)
	}
}

func TestKeysUnderAHeaderItCannotReadAreInNoTable(t *testing.T) {
	text := "[settings]\ndisable_tools = [\"go\"]\n[\"weird]name\"]\ndisable_tools = [\"x\"]\n"
	if names, _, why := disabled(text, nil); len(names) != 1 || names[0] != "go" || why != "" {
		t.Errorf("disabled %q, %q", names, why)
	}
}
