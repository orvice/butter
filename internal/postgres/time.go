package postgres

import "time"

// Now is the current time in the precision of a timestamptz column, so a row
// just written and the same row read back have equal times.
func Now() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }
