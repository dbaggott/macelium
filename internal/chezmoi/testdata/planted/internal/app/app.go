package app

import (
	"os/exec"
	"path/filepath"
)

const binary = "chezmoi"

func plantedCall() {
	_ = exec.Command("chezmoi", "apply").Run()
	argv := []string{"chezmoi", "status"}
	_ = exec.Command(argv[0], argv[1:]...).Run()
	_ = exec.Command(binary).Run()
	// A path is not a call.
	_ = filepath.Join("config", "chezmoi")
}
