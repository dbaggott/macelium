package app

import "os/exec"

func testRunsChezmoi() { _ = exec.Command("chezmoi", "apply").Run() }
