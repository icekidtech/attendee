package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ParseDuration parses a duration string with support for days (d)
// Examples: "15m", "7d", "24h", "30s"
func ParseDuration(durationStr string) (time.Duration, error) {
	if durationStr == "" {
		return 0, fmt.Errorf("duration string cannot be empty")
	}

	durationStr = strings.TrimSpace(durationStr)

	// Check if duration contains 'd' for days
	if strings.Contains(durationStr, "d") {
		// Extract number and 'd'
		re := regexp.MustCompile(`^(\d+)d$`)
		matches := re.FindStringSubmatch(durationStr)

		if len(matches) > 0 {
			days, err := strconv.Atoi(matches[1])
			if err != nil {
				return 0, fmt.Errorf("invalid duration format: %s", durationStr)
			}
			return time.Duration(days) * 24 * time.Hour, nil
		}

		return 0, fmt.Errorf("invalid duration format: %s", durationStr)
	}

	// Use standard Go duration parser for other formats
	return time.ParseDuration(durationStr)
}
