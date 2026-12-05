package update

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Byte counts are shown in decimal (SI) units.
const byteUnit = 1000

var byteUnits = []string{"B", "kB", "MB", "GB", "TB"}

// byteScale picks the unit n is shown in. Values that would round up to
// 1000 of a unit move on to the next one.
func byteScale(n int64) (divisor float64, unit string) {
	divisor = 1
	index := 0

	for index < len(byteUnits)-1 && float64(n)/divisor >= byteUnit-0.05 {
		divisor *= byteUnit
		index++
	}

	return divisor, byteUnits[index]
}

// scaled renders n in units of divisor with at most one decimal.
func scaled(n int64, divisor float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(float64(n)/divisor, 'f', 1, 64), ".0")
}

// formatBytes renders a byte count such as "5.2 MB".
func formatBytes(n int64) string {
	divisor, unit := byteScale(n)

	return scaled(n, divisor) + " " + unit
}

// formatByteProgress renders "43.5 / 64 MB", in the unit of the total.
func formatByteProgress(current, total int64) string {
	divisor, unit := byteScale(total)

	return scaled(current, divisor) + " / " + scaled(total, divisor) + " " + unit
}

// formatDuration renders a coarse duration such as "8s" or "1m 05s".
func formatDuration(d time.Duration) string {
	seconds := int64(d.Round(time.Second) / time.Second)

	switch {
	case seconds < 60:
		return fmt.Sprintf("%ds", seconds)
	case seconds < 3600:
		return fmt.Sprintf("%dm %02ds", seconds/60, seconds%60)
	default:
		return fmt.Sprintf("%dh %02dm", seconds/3600, seconds%3600/60)
	}
}

const (
	// speedSampleInterval is the shortest span a speed sample covers.
	speedSampleInterval = 200 * time.Millisecond

	// speedSmoothing is the weight of the newest sample.
	speedSmoothing = 0.3

	// speedFloor is the rate in bytes per second below which a transfer is
	// considered stalled.
	speedFloor = 1.0
)

// speedMeter is an exponentially weighted transfer speed estimate.
type speedMeter struct {
	at      time.Time
	bytes   int64
	value   float64
	sampled bool
}

// start resets the meter at the beginning of a transfer.
func (m *speedMeter) start(now time.Time) {
	*m = speedMeter{at: now}
}

// sample records that current bytes have been transferred at now.
func (m *speedMeter) sample(current int64, now time.Time) {
	elapsed := now.Sub(m.at)
	if elapsed < speedSampleInterval {
		return
	}

	rate := float64(current-m.bytes) / elapsed.Seconds()

	if m.sampled {
		rate = speedSmoothing*rate + (1-speedSmoothing)*m.value
	}

	if rate < speedFloor {
		rate = 0
	}

	m.at, m.bytes, m.value, m.sampled = now, current, rate, true
}

// rate returns the estimate in bytes per second, zero when unknown.
func (m *speedMeter) rate() float64 {
	return m.value
}
