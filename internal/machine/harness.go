//go:build harness

package machine

import (
	"os"
	"strconv"
)

func init() {
	if known, err := strconv.Atoi(os.Getenv("MACELIUM_HARNESS_MACHINE_CONTRACT")); err == nil {
		KnownContract = known
	}
}
