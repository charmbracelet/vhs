package main

import (
	"fmt"
	"testing"
	"time"
)

// clockRule is what Record asks of its clock: when the next frame is due,
// and, when a frame is taken, how many times to repeat the last one.
type clockRule interface {
	due() time.Time
	tick(now time.Time, recording bool) int
}

// relativeClock is the rule Record had in v2.0.0: each frame is due one
// interval after the last frame was taken, so lateness carries over. It
// is here to show the checks below fail on it.
type relativeClock struct {
	next     time.Time
	interval time.Duration
}

func (c *relativeClock) due() time.Time { return c.next }

func (c *relativeClock) tick(now time.Time, _ bool) int {
	c.next = now.Add(c.interval)
	return 0
}

// record takes frames from c as Record does, until end, and returns how
// many frames the video gets: each recorded frame taken, and each repeat.
// take says when the frame due at due is taken; recording says whether a
// frame taken at now is recorded.
func record(c clockRule, end time.Time, take func(due time.Time) time.Time, recording func(now time.Time) bool) (frames, repeats int) {
	for {
		now := take(c.due())
		if !now.Before(end) {
			return frames, repeats
		}
		rec := recording(now)
		r := c.tick(now, rec)
		if rec {
			frames += 1 + r
			repeats += r
		}
	}
}

// checkLength says whether a video of frames frames lasts as long as the
// recorded time, give or take the one frame due at the very end.
func checkLength(frames int, recorded, interval time.Duration) error {
	want := int(recorded / interval)
	if frames < want-1 || frames > want {
		return fmt.Errorf("%d frames for %v at %v a frame, want %d (a %v video)",
			frames, recorded, interval, want, time.Duration(frames)*interval)
	}
	return nil
}

var (
	t0     = time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	fps24  = time.Second / 24
	always = func(time.Time) bool { return true }
	onTime = func(due time.Time) time.Time { return due }
	lateBy = func(d time.Duration) func(time.Time) time.Time {
		return func(due time.Time) time.Time { return due.Add(d) }
	}
	minutes = func(m float64) time.Duration { return time.Duration(m * float64(time.Minute)) }
)

func TestFrameClockOnTime(t *testing.T) {
	c := newFrameClock(t0, fps24)
	for k := 1; k <= 100; k++ {
		if want := t0.Add(time.Duration(k) * fps24); !c.due().Equal(want) {
			t.Fatalf("frame %d due at %v, want %v", k, c.due(), want)
		}
		if r := c.tick(c.due(), true); r != 0 {
			t.Fatalf("frame %d taken on time repeats %d, want 0", k, r)
		}
	}
	frames, _ := record(newFrameClock(t0, fps24), t0.Add(10*time.Second), onTime, always)
	if err := checkLength(frames, 10*time.Second, fps24); err != nil {
		t.Fatal(err)
	}
}

// Timers on macOS fire about 1 ms late, every one. Measured on vhs v2.0.0,
// 2026-12-14: 300 s at 24 fps gave 7024 frames, a 292.6 s video.
func TestFrameClockLateTimersDontAddUp(t *testing.T) {
	end := t0.Add(minutes(5))
	c := newFrameClock(t0, fps24)
	frames, repeats := record(c, end, lateBy(time.Millisecond), always)
	if err := checkLength(frames, minutes(5), fps24); err != nil {
		t.Fatal(err)
	}
	if repeats != 0 {
		t.Fatalf("a 1 ms late timer repeated %d frames, want 0", repeats)
	}
	// Still on the grid after 7200 late frames.
	if off := c.due().Sub(t0) % fps24; off != 0 {
		t.Fatalf("frames due %v off the grid after five minutes", off)
	}
}

func TestFrameClockRepeatsMissedFrames(t *testing.T) {
	for _, tc := range []struct {
		late   time.Duration
		repeat int
	}{
		{0, 0},
		{time.Millisecond, 0},
		{fps24 - time.Nanosecond, 0},
		{fps24, 1},
		{fps24*5/2 + 3*time.Millisecond, 2},
		{10 * fps24, 10},
	} {
		t.Run(tc.late.String(), func(t *testing.T) {
			c := newFrameClock(t0, fps24)
			c.tick(c.due(), true)
			due := c.due()
			now := due.Add(tc.late)
			if r := c.tick(now, true); r != tc.repeat {
				t.Fatalf("taken %v late: repeat %d, want %d", tc.late, r, tc.repeat)
			}
			// The next frame is the first due after now, on the grid.
			next := c.due()
			if !next.After(now) || next.Sub(now) > fps24 || next.Sub(t0)%fps24 != 0 {
				t.Fatalf("taken at %v, next due %v: want the first grid time after", now.Sub(t0), next.Sub(t0))
			}
		})
	}
}

// A frame slow to draw makes the next one late by more than an interval.
func TestFrameClockStallsKeepLength(t *testing.T) {
	n := 0
	stall := func(due time.Time) time.Time {
		n++
		if n%100 == 0 {
			return due.Add(120 * time.Millisecond)
		}
		return due.Add(time.Millisecond)
	}
	frames, repeats := record(newFrameClock(t0, fps24), t0.Add(time.Minute), stall, always)
	if err := checkLength(frames, time.Minute, fps24); err != nil {
		t.Fatal(err)
	}
	if repeats == 0 {
		t.Fatal("120 ms stalls repeated no frames")
	}
}

// hideRun records 5 s with the middle second hidden and the first frame
// after Show taken three intervals late, and returns the video's frames.
// That frame has nothing recorded before it to repeat, so a right clock
// gives three fewer frames than the 4 s recorded.
func hideRun(c clockRule) int {
	hideAt, showAt, end := t0.Add(2*time.Second), t0.Add(3*time.Second), t0.Add(5*time.Second)
	shown := func(now time.Time) bool { return now.Before(hideAt) || !now.Before(showAt) }
	first := true
	take := func(due time.Time) time.Time {
		if first && !due.Before(showAt) {
			first = false
			return due.Add(3 * fps24)
		}
		return due
	}
	frames, _ := record(c, end, take, shown)
	return frames
}

// Nothing is repeated across Hide: the hidden time isn't in the video.
func TestFrameClockNoRepeatAcrossHide(t *testing.T) {
	if err := checkLength(hideRun(newFrameClock(t0, fps24))+3, 4*time.Second, fps24); err != nil {
		t.Fatal(err)
	}

	// Hidden frames, and the first recorded one, repeat nothing.
	c := newFrameClock(t0, fps24)
	if r := c.tick(c.due().Add(5*fps24), true); r != 0 {
		t.Fatalf("the first frame repeated %d, want 0", r)
	}
	if r := c.tick(c.due().Add(5*fps24), false); r != 0 {
		t.Fatalf("a hidden frame repeated %d, want 0", r)
	}
	if r := c.tick(c.due().Add(5*fps24), true); r != 0 {
		t.Fatalf("the first frame after Show repeated %d, want 0", r)
	}
	if r := c.tick(c.due().Add(5*fps24), true); r != 5 {
		t.Fatalf("a recorded frame after a recorded one repeated %d, want 5", r)
	}
}

// The checks above fail on v2.0.0's rule: this is what they guard.
func TestFrameClockChecksCatchV2Rule(t *testing.T) {
	t.Run("late timers", func(t *testing.T) {
		frames, _ := record(&relativeClock{next: t0.Add(fps24), interval: fps24},
			t0.Add(minutes(5)), lateBy(time.Millisecond), always)
		if err := checkLength(frames, minutes(5), fps24); err == nil {
			t.Fatalf("checkLength passed v2.0.0's rule with %d frames", frames)
		}
		// The measured loss: 7200 frames due, about 7024 taken.
		if frames < 7000 || frames > 7050 {
			t.Fatalf("v2.0.0's rule took %d frames, want about 7024 as measured", frames)
		}
	})
	t.Run("stalls", func(t *testing.T) {
		n := 0
		stall := func(due time.Time) time.Time {
			n++
			if n%100 == 0 {
				return due.Add(120 * time.Millisecond)
			}
			return due
		}
		frames, _ := record(&relativeClock{next: t0.Add(fps24), interval: fps24},
			t0.Add(time.Minute), stall, always)
		if err := checkLength(frames, time.Minute, fps24); err == nil {
			t.Fatalf("checkLength passed v2.0.0's rule with stalls, %d frames", frames)
		}
	})
	t.Run("repeat across hide", func(t *testing.T) {
		frames := hideRun(forgetsHide{newFrameClock(t0, fps24)})
		if err := checkLength(frames+3, 4*time.Second, fps24); err == nil {
			t.Fatalf("checkLength passed a clock that repeats across Hide, %d frames", frames)
		}
	})
}

// forgetsHide is frameClock without its memory of whether the last frame
// was recorded: it repeats a frame for every one missed, even when the
// last frame was hidden. The mistake TestFrameClockNoRepeatAcrossHide
// guards against.
type forgetsHide struct{ c *frameClock }

func (f forgetsHide) due() time.Time { return f.c.due() }

func (f forgetsHide) tick(now time.Time, recording bool) int {
	missed := 0
	if late := now.Sub(f.c.due()); late > 0 {
		missed = int(late / f.c.interval)
	}
	f.c.tick(now, recording)
	if !recording {
		return 0
	}
	return missed
}
