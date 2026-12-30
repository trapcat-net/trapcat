// Package java holds the plugin for game servers with plugins in Java.
package java

import _ "embed"

// Plugin is src, compiled. After a change, run `make java`, which needs JDK 17.
//
//go:embed trapcat.jar
var Plugin []byte

// Config is the settings file of the plugin, without a token.
//
//go:embed src/config.yml
var Config string
