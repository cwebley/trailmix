// Package lua supplies the plugin's peer checks to plugin-free editors.
package lua

import _ "embed"

//go:embed trailmix/peers.lua
var Peers string
