package app

import (
	"os/exec"
	"path/filepath"
	"strings"
)

const binary = "chezmoi"

func plantedCall() {
	_ = exec.Command("chezmoi", "apply").Run()
	argv := []string{"chezmoi", "status"}
	_ = exec.Command(argv[0], argv[1:]...).Run()
	_ = exec.Command(binary).Run()
	bin := "chezmoi"
	_ = exec.Command(bin).Run()
	_ = exec.Command(name()).Run()
	_ = exec.Command(strings.Join([]string{"chezmoi"}, ""), strings.Join(nil, "chezmoi")).Run()
	// A path is not a command.
	_ = filepath.Join("config", "chezmoi")
}

func name() string { return "chezmoi" }
