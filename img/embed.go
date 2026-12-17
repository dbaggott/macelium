// Package img holds the diagrams the state repo's README shows.
package img

import _ "embed"

//go:embed macelium-flow-dark.png
var FlowDark []byte

//go:embed macelium-flow-light.png
var FlowLight []byte

//go:embed macelium-way-dark.png
var WayDark []byte

//go:embed macelium-way-light.png
var WayLight []byte
