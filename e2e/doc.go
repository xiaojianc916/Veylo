// Package e2e drives a real Veylo window through MyGo's automation plugin. The
// test runs only with -tags e2e and VEYLO_E2E=1, because it needs a display and
// a built app; release builds never include the plugin (plan 7.4).
package e2e
