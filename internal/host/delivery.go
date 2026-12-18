package host

import "fmt"

// Delivery bounds the in-memory queue and disk spool used between event
// producers and a possibly stalled consumer. Overflow is spooled to an
// unlinked temporary file; once MaxSpoolBytes is exhausted further
// observations are dropped and counted in the terminal payload instead of
// blocking supervision.
const (
	DefaultMaxQueuedEvents = 64
	DefaultMaxSpoolBytes   = int64(8 << 20)
	MaxSpoolBytesLimit     = int64(64 << 20)
)

// DeliveryPolicy configures bounded event delivery. The zero value
// normalizes to 64 queued events and an 8 MiB spool.
type DeliveryPolicy struct {
	MaxQueuedEvents int   `json:"max_queued_events"`
	MaxSpoolBytes   int64 `json:"max_spool_bytes"`
}

// Normalize fills default values.
func (d DeliveryPolicy) Normalize() DeliveryPolicy {
	if d.MaxQueuedEvents == 0 {
		d.MaxQueuedEvents = DefaultMaxQueuedEvents
	}
	if d.MaxSpoolBytes == 0 {
		d.MaxSpoolBytes = DefaultMaxSpoolBytes
	}
	return d
}

// Validate reports whether d (after normalization) is supported.
func (d DeliveryPolicy) Validate() error {
	d = d.Normalize()
	if d.MaxQueuedEvents < 1 || d.MaxQueuedEvents > 4096 {
		return fmt.Errorf("%w: max queued events %d out of range [1,4096]", ErrInvalidSpec, d.MaxQueuedEvents)
	}
	if d.MaxSpoolBytes < 4<<10 || d.MaxSpoolBytes > MaxSpoolBytesLimit {
		return fmt.Errorf("%w: max spool bytes %d out of range [%d,%d]", ErrInvalidSpec, d.MaxSpoolBytes, 4<<10, MaxSpoolBytesLimit)
	}
	return nil
}
