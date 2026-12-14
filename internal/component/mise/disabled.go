package mise

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/miseconfig"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/run"
)

const disableTools = "settings.disable_tools"

// Disabled returns the tools that disable_tools in this Mac's own config
// turns off.
func Disabled(home string) ([]string, error) {
	path := miseconfig.LocalConfig(home)
	if !paths.Exists(path) {
		return nil, nil
	}
	out, errs, status := run.Split("mise", "-C", home, "config", "get", "--file", path, disableTools)
	switch {
	case status != 0 && strings.Contains(errs, "Key not found"), status == 0 && out == "":
		return nil, nil
	case status != 0:
		return nil, errors.New(run.Failure("mise config get "+disableTools, strings.TrimSpace(out+"\n"+errs), status))
	}
	var tools []string
	if err := json.Unmarshal([]byte(out), &tools); err != nil {
		return nil, errors.New(path + ": disable_tools is not a list of names")
	}
	return tools, nil
}

// disable adds tools to disable_tools in this Mac's own config.
func disable(rec *history.Record, home string, tools []string) error {
	return setDisabled(rec, home, "--append", tools)
}

// Enable removes tools from disable_tools in this Mac's own config.
func Enable(rec *history.Record, home string, tools []string) error {
	return setDisabled(rec, home, "--remove", tools)
}

// setDisabled has mise edit disable_tools, how being its flag for the edit, in
// this Mac's own config, which it creates, with LocalFileMode.
func setDisabled(rec *history.Record, home, how string, tools []string) error {
	path := miseconfig.LocalConfig(home)
	// Whether a tool is disabled is the user's choice.
	if err := rec.SaveFile(history.Change{Path: path, Effect: history.Edit, By: "mise", Why: history.Asked}); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, component.LocalFileMode)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Chmod(component.LocalFileMode), f.Close()); err != nil {
		return err
	}
	for _, t := range tools {
		if out, status := run.Capture(nil, "mise", "-C", home, "config", "set", "--file", path, how, disableTools, t); status != 0 {
			return errors.New(run.Failure("mise config set "+disableTools, out, status))
		}
	}
	return nil
}
