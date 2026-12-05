package offline

import (
	"time"

	"k8s.io/utils/clock"
)

// fixedClock is a clock stopped at the capture end: time never advances, so no
// hold matures and no timer fires.
type fixedClock struct{ at time.Time }

// Now implements clock.PassiveClock.
func (c fixedClock) Now() time.Time { return c.at }

// Since implements clock.PassiveClock.
func (c fixedClock) Since(t time.Time) time.Duration { return c.at.Sub(t) }

// After implements clock.Clock with a channel that never fires.
func (fixedClock) After(time.Duration) <-chan time.Time { return nil }

// NewTimer implements clock.Clock with a timer that never fires.
func (fixedClock) NewTimer(time.Duration) clock.Timer { return stopped{} }

// Sleep implements clock.Clock; time does not pass.
func (fixedClock) Sleep(time.Duration) {}

// Tick implements clock.Clock with a channel that never fires.
func (fixedClock) Tick(time.Duration) <-chan time.Time { return nil }

// NewTicker implements clock.WithTicker with a ticker that never fires.
func (fixedClock) NewTicker(time.Duration) clock.Ticker { return stoppedTicker{} }

// stopped is a timer that never fires.
type stopped struct{}

// C implements clock.Timer.
func (stopped) C() <-chan time.Time { return nil }

// Stop implements clock.Timer.
func (stopped) Stop() bool { return false }

// Reset implements clock.Timer.
func (stopped) Reset(time.Duration) bool { return false }

// stoppedTicker is a ticker that never fires.
type stoppedTicker struct{}

// C implements clock.Ticker.
func (stoppedTicker) C() <-chan time.Time { return nil }

// Stop implements clock.Ticker.
func (stoppedTicker) Stop() {}
