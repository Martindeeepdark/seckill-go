package config

import (
	"fmt"
	"os"
	"time"
)

// CloseOrderDelay lets the queue and fallback scheduler share one deployment setting.
func CloseOrderDelay(fallback time.Duration) (time.Duration, error) {
	if value := os.Getenv("SECKILL_CLOSE_ORDER_DELAY"); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil || d <= 0 {
			return 0, fmt.Errorf("SECKILL_CLOSE_ORDER_DELAY must be a positive duration")
		}
		return d, nil
	}
	if fallback <= 0 {
		return 0, fmt.Errorf("jobs.close_order.delay must be a positive duration")
	}
	return fallback, nil
}
