package chezmoi

import "os/exec"

func plantedState() {
	_ = exec.Command("chezmoi", "state", "dump").Run()
}
