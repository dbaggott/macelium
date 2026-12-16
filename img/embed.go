// Package img holds the flow diagrams the state repo's README shows.
package img

import _ "embed"

// FlowDark and FlowLight are the two diagrams, for a dark and a light
// background.
//
//go:embed macelium-flow-dark.png
var FlowDark []byte

//go:embed macelium-flow-light.png
var FlowLight []byte
