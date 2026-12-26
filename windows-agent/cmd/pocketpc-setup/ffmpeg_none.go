//go:build windows && !bundleffmpeg

package main

func hasBundledFFmpeg() bool { return false }

func extractFFmpeg(installDir string) error { return nil }
