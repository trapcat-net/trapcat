// Package amxx holds the plugin for game servers with .amxx plugins.
package amxx

import _ "embed"

// Plugin is trapcat.sma, compiled. After a change, compile it again with the
// compiler that the workflow in .github uses.
//
//go:embed trapcat.amxx
var Plugin []byte

// Include lets other plugins ban with Trapcat.
//
//go:embed trapcat.inc
var Include []byte
