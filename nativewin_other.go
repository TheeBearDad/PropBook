//go:build !windows

package main

// On macOS and Linux the journal still opens in a Chrome/Edge/Brave app window.
func runNativeWindow(string) bool { return false }
