//go:build e2e

package main

// The automation plugin lets an external client drive the running app, which
// is how the end-to-end test exercises the real window (plan 7.4). Release
// builds do not include this file.
import _ "github.com/egoist/mygo/plugins/automation"
