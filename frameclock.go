package main

import "time"

// frameClock says when each frame of a recording is due, and how many
// times to repeat the last frame so the video keeps the recording's
// length.
//
// Frames are due every interval from the start, not every interval from
// the last frame: a timer that fires late doesn't move the frames after
// it. A frame taken a whole interval or more late has missed the frames
// due before it; the screen showed the last frame through them, so the
// last frame is repeated for each, as long as both were recorded.
type frameClock struct {
	next     time.Time
	interval time.Duration
	// recorded is whether the last frame taken was recorded, and so may
	// be repeated.
	recorded bool
}

// newFrameClock starts a clock at start whose frames are interval apart.
// The first frame is due one interval after start.
func newFrameClock(start time.Time, interval time.Duration) *frameClock {
	return &frameClock{next: start.Add(interval), interval: interval}
}

// due is when the next frame is due.
func (c *frameClock) due() time.Time {
	return c.next
}

// tick is called when a frame is taken at now, recorded or not. It moves
// the clock to the next frame due after now, and reports how many times
// to repeat the last frame before this one: once for each frame due
// before now and missed, when the last frame and this one are both
// recorded.
func (c *frameClock) tick(now time.Time, recording bool) (repeat int) {
	missed := 0
	if late := now.Sub(c.next); late > 0 {
		missed = int(late / c.interval)
	}
	c.next = c.next.Add(time.Duration(missed+1) * c.interval)
	if recording && c.recorded {
		repeat = missed
	}
	c.recorded = recording
	return repeat
}
