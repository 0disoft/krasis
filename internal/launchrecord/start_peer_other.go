//go:build !linux

package launchrecord

func StartPeerUI(path string) error { return Start(path) }
