package identity

import (
	"fmt"
	"os"
	"strconv"

	"github.com/Martindeeepdark/go-common/snowflake"
)

// InitSnowflake validates the process-wide ID source before accepting work.
// Set a distinct SNOWFLAKE_MACHINE_ID per replica when interface discovery is unavailable.
func InitSnowflake() error {
	var opts []snowflake.Option
	if raw, ok := os.LookupEnv("SNOWFLAKE_MACHINE_ID"); ok {
		id, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return fmt.Errorf("invalid SNOWFLAKE_MACHINE_ID: %w", err)
		}
		opts = append(opts, snowflake.WithMachineID(func() (uint16, error) { return uint16(id), nil }))
	}
	if err := snowflake.InitDefault(opts...); err != nil {
		return fmt.Errorf("init ID generator: %w", err)
	}

	return nil
}
