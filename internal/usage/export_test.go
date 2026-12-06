package usage

import "time"

// SetDrainTimeout sets drainTimeout and returns what puts it back.
func SetDrainTimeout(d time.Duration) (restore func()) {
	old := drainTimeout
	drainTimeout = d
	return func() { drainTimeout = old }
}
