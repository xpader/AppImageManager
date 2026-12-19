//go:build e2e

package main

// The automation plugin lets mygo-automation drive the running app for
// end-to-end checks. Release builds keep it out.
import _ "github.com/egoist/mygo/plugins/automation"
