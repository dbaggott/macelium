package component

import (
	"strings"

	"github.com/dbaggott/macelium/internal/paths"
)

// Own is one of macelium's own files, or a folder of them: its machinery, or
// a local file it writes this Mac's content to.
type Own struct {
	// Path is as paths.Comparable gives it.
	Path   string
	Folder bool
	// Why returns why the catalog can't take a path it covers, as shown.
	Why func(shown string) string
}

// NeverShared is macelium's own files, which no Mac shares, whatever route a
// file takes to the state repo.
type NeverShared []Own

// NewOwn returns path, a folder when folder is, as one of macelium's own.
func NewOwn(path string, folder bool, why func(shown string) string) Own {
	return Own{Path: paths.Comparable(path, folder), Folder: folder, Why: why}
}

// Of returns the most specific of n that covers path, and whether one does.
func (n NeverShared) Of(path string) (Own, bool) {
	compared := paths.Comparable(path, false)
	var match *Own
	for i, o := range n {
		covers := compared == o.Path || o.Folder && strings.HasPrefix(compared, o.Path+"/")
		if covers && (match == nil || len(o.Path) > len(match.Path)) {
			match = &n[i]
		}
	}
	if match == nil {
		return Own{}, false
	}
	return *match, true
}

// Has reports whether path is one of macelium's own files.
func (n NeverShared) Has(path string) bool {
	_, ok := n.Of(path)
	return ok
}
