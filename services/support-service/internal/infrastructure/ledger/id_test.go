package ledger

import (
	"testing"

	"github.com/Martindeeepdark/go-common/snowflake"
)

// Unit tests must not depend on network interfaces or private IPv4 routing.
func TestMain(m *testing.M) {
	snowflake.Init(snowflake.WithMachineID(func() (uint16, error) { return 1, nil }))
	m.Run()
}
