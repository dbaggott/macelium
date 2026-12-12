package app

import (
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/component/apps"
	"github.com/dbaggott/macelium/internal/component/brew"
	"github.com/dbaggott/macelium/internal/component/dotfiles"
	"github.com/dbaggott/macelium/internal/component/guard"
	"github.com/dbaggott/macelium/internal/component/macos"
	"github.com/dbaggott/macelium/internal/component/mise"
	"github.com/dbaggott/macelium/internal/component/repo"
)

// registry is every built-in component, in order. The order is the
// scheduled check's log line's, so a new component goes last; within a stage
// it is also the order of diff's sections and of resolve's restores.
var registry = []func() component.Component{
	dotfiles.New,
	brew.New,
	repo.New,
	mise.New,
	macos.New,
	apps.New,
	guard.New,
}

func newComponents() []component.Component {
	components := make([]component.Component, len(registry))
	for i, newComponent := range registry {
		components[i] = newComponent()
	}
	return components
}
