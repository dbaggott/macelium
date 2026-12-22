// Package machine is the contract this machine's own files are written to:
// those in macelium's config folder. One declaration covers the folder, in a
// file of its own that is read before any other there, so restoring one of
// the others from the history can't take the declaration with it.
//
// A reader stops on a contract newer than KnownContract and reads every
// older one. A writer raises the contract only when what it writes needs the
// newer format, and nothing macelium does lowers it.
package machine

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/declare"
	"github.com/dbaggott/macelium/internal/history"
	"github.com/dbaggott/macelium/internal/paths"
	"github.com/dbaggott/macelium/internal/wording"
)

// BaseContract is the contract of a machine with no contract file.
const BaseContract = 1

// KnownContract is the newest contract this macelium reads and writes: 2 is
// the first whose ignored takes a catalog pattern, and 3 the first whose
// ignored takes a folder. The test build takes a
// newer one from MACELIUM_HARNESS_MACHINE_CONTRACT, and the tests set one, to
// exercise what a newer contract's writer does.
var KnownContract = 3

// ContractFile returns the path of the file declaring the contract.
func ContractFile(home string) string {
	return filepath.Join(paths.MaceliumConfig(home), "contract")
}

// NewerContractError is the refusal of a contract newer than this macelium
// reads, which an upgrade may resolve.
type NewerContractError struct{ msg string }

func (e NewerContractError) Error() string { return e.msg }

// ReadContract returns the contract this machine's files are written to:
// BaseContract with no contract file, or why it can't be read, a
// NewerContractError when it is newer than KnownContract.
func ReadContract(home string) (int, error) {
	path := ContractFile(home)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return BaseContract, nil
	}
	shown := component.Tilde(home, path)
	if err != nil {
		return 0, fmt.Errorf("could not read %s: %w", shown, err)
	}
	return ParseContract(shown, data)
}

// ParseContract returns the contract data declares, data being the text of
// a contract file, shown as messages name it, or why it declares none this
// macelium reads.
func ParseContract(shown string, data []byte) (int, error) {
	declared, found := declare.Contract(data)
	switch {
	case !found:
		return 0, errors.New(shown + wording.Fill(" has no `contract <n>` line naming the contract this {machine}'s files are written to"))
	case !declare.ContractNumber.MatchString(declared):
		return 0, fmt.Errorf("%s: contract %s: not a contract number", shown, declared)
	}
	contract, err := strconv.Atoi(declared)
	if err != nil || contract > KnownContract {
		return 0, NewerContractError{fmt.Sprintf(wording.Fill("%s is written to {machine} contract %s, and this macelium reads {machine} contract %d: upgrade macelium (`brew upgrade macelium`)"), shown, declared, KnownContract)}
	}
	f, errs, err := declare.Parse(shown, data, []string{"contract"})
	switch {
	case err != nil:
		return 0, errors.New(shown + " does not parse: " + err.Error())
	case len(f.Stray) > 0:
		return 0, errors.New(shown + " holds more than its `contract <n>` line:\n" + strings.Join(f.Stray, "\n"))
	case len(errs) > 0:
		return 0, errors.New(shown + " declares its contract wrongly:\n" + strings.Join(errs, "\n"))
	case len(f.Declarations) > 1:
		return 0, fmt.Errorf("%s:%d: contract is declared more than once", shown, f.Declarations[1].Line)
	}
	return contract, nil
}

// WriteFile writes path, one of this machine's own files, as
// component.WriteLocalFile does, text being in the format of contract. When
// the contract file declares an older contract, it raises it first, through
// the same history, so a failure between the two writes leaves text unwritten
// under the raised contract, which reads it, rather than written under the
// older one, which can't.
func WriteFile(rec *history.Record, by string, why history.Why, home string, contract int, path, text string) error {
	current, err := ReadContract(home)
	if err != nil {
		return err
	}
	if current < contract {
		if err := component.WriteLocalFile(rec, by, why, ContractFile(home), fmt.Sprintf("contract %d\n", contract)); err != nil {
			return err
		}
	}
	return component.WriteLocalFile(rec, by, why, path, text)
}
