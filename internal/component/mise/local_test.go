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

func TestDropRequestDeletesTheToolsLineOnly(t *testing.T) {
	text := "# mine\n[tools]\nnode = \"22\" # local\n\"npm:prettier\" = \"3\"\n[settings]\nnode = 1\n"
	got, changed, why := dropRequest(text, "node")
	if why != "" || !changed || got != "# mine\n[tools]\n\"npm:prettier\" = \"3\"\n[settings]\nnode = 1\n" {
		t.Errorf("dropRequest = %q, %v, %q", got, changed, why)
	}
	got, changed, why = dropRequest(text, "npm:prettier")
	if why != "" || !changed || strings.Contains(got, "prettier") {
		t.Errorf("dropRequest = %q, %v, %q", got, changed, why)
	}
	if got, changed, why := dropRequest(text, "go"); got != text || changed || why != "" {
		t.Errorf("dropRequest of a tool not requested = %q, %v, %q", got, changed, why)
	}
}

func TestDropRequestRefusesWhatIsNotOneSimpleLine(t *testing.T) {
	for _, tc := range []struct{ name, text, why string }{
		{"spanning lines", "[tools]\nnode = [\n  \"22\",\n]\n", "line 2 requests node over more than one line"},
		{"a table of its own", "[tools.node]\nversion = \"22\"\n", "the request for node is a table of its own"},
		{"a dotted key", "tools.node = \"22\"\n", "line 1 requests node with a dotted key outside [tools]"},
		{"twice", "[tools]\nnode = \"22\"\n'node' = \"20\"\n", "node is requested more than once"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed, why := dropRequest(tc.text, "node")
			if why != tc.why || changed || got != tc.text {
				t.Errorf("dropRequest = %q, %v, %q; want why %q", got, changed, why, tc.why)
			}
		})
	}
}

func TestEntriesSkipTheLinesAValueSpans(t *testing.T) {
	text := "[settings]\nenv = \"\"\"\n[tools]\nnode = \"1\"\n\"\"\"\n[tools]\ngo = [\n  \"1\",\n]\n"
	if i, why := request(text, "node"); i != -1 || why != "" {
		t.Errorf("request(node) = %d, %q", i, why)
	}
	if _, why := request(text, "go"); why != "line 7 requests go over more than one line" {
		t.Errorf("request(go) why %q", why)
	}
}

func TestKeysUnderAHeaderItCannotReadAreInNoTable(t *testing.T) {
	text := "[tools]\nnode = \"22\"\n[\"weird]name\"]\nnode = \"x\"\n"
	if i, why := request(text, "node"); i != 1 || why != "" {
		t.Errorf("request = %d, %q", i, why)
	}
}
