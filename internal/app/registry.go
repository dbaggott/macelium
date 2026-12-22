package app

import (
	"github.com/dbaggott/macelium/internal/component"
	"github.com/dbaggott/macelium/internal/platform"
)

func newComponents() []component.Component {
	var components []component.Component
	for _, newComponent := range platform.Current().Components {
		components = append(components, newComponent())
	}
	return components
}
