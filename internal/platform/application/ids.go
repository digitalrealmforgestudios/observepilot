// Package application holds helpers shared by platform use cases.
package application

import (
	"crypto/rand"
	"encoding/hex"
)

// NewID returns a random, prefixed identifier (e.g. srv_3f2a…).
func NewID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b)
}
