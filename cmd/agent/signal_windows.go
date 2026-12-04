//go:build windows

package main

import "os"

// notifyReload is a no-op on Windows (no SIGHUP); restart the service to reload.
func notifyReload(chan os.Signal) {}
