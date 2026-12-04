//go:build windows

package logging

import "os"

// fileID is not available on Windows; rotation is detected by truncation.
func fileID(os.FileInfo) string { return "" }
