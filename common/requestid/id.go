// Package requestid generates opaque business identifiers independently of telemetry.
package requestid

import (
	"crypto/rand"
	"encoding/hex"
)

func New() string {
	var b [16]byte
	for b == [16]byte{} {
		rand.Read(b[:])
	}
	return hex.EncodeToString(b[:])
}
