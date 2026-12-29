// Package lua holds the script for game servers scripted in Lua.
package lua

import _ "embed"

// Manifest tells the game server what the script is.
//
//go:embed fxmanifest.lua
var Manifest []byte

// Script is what runs on the game server.
//
//go:embed server.lua
var Script []byte
