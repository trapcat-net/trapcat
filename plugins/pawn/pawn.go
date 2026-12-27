// Package pawn holds the compiled script for game servers scripted in Pawn.
package pawn

import _ "embed"

// Script is filterscript/trapcat.pwn, compiled.
//
// To compile it again after a change to it or to trapcat.inc, run
// `make pawn`, which needs the Pawn compiler 3.10.
//
//go:embed filterscript/trapcat.amx
var Script []byte
