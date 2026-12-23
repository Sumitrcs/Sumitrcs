package volley

import (
	"math"
	"math/bits"
	"time"
)

// Histogram records durations in constant memory, however many requests
// there are, and answers percentile questions within about 1.6%.
//
// Storing every latency and sorting them would be exact, but a long test
// can make millions of requests. Instead, values are counted in buckets:
// each power of two (1-2 µs, 2-4 µs, 4-8 µs ...) is split into 64 equal
// sub-buckets. A bucket is never wider than 1/64 of the values in it,
// so the relative error stays small for both 1 ms and 10 s. This is the
// idea behind HdrHistogram, the library many load testers use.
type Histogram struct {
	counts   [64 * subBuckets]uint64
	total    uint64
	sum      time.Duration
	min, max time.Duration
}

const (
	subBits    = 6
	subBuckets = 1 << subBits // 64
)

// bucket returns the bucket index for a value in microseconds.
func bucket(us uint64) int {
	if us < subBuckets {
		return int(us) // the first 64 µs get one bucket each
	}
	exp := bits.Len64(us) - 1 - subBits // how far above 64 µs, in powers of two
	sub := us >> exp                    // the top 7 bits: 64..127
	return (exp+1)*subBuckets + int(sub-subBuckets)
}

// bucketUpper is the largest value (in µs) that falls into bucket i.
func bucketUpper(i int) uint64 {
	if i < subBuckets {
		return uint64(i)
	}
	exp := i/subBuckets - 1
	sub := uint64(i%subBuckets + subBuckets)
	return (sub+1)<<exp - 1
}

func (h *Histogram) Record(d time.Duration) {
	if d < 0 {
		d = 0
	}
	us := uint64(d / time.Microsecond)
	i := bucket(us)
	if i >= len(h.counts) {
		i = len(h.counts) - 1
	}
	h.counts[i]++
	if h.total == 0 || d < h.min {
		h.min = d
	}
	if d > h.max {
		h.max = d
	}
	h.total++
	h.sum += d
}

func (h *Histogram) Count() uint64      { return h.total }
func (h *Histogram) Min() time.Duration { return h.min }
func (h *Histogram) Max() time.Duration { return h.max }

func (h *Histogram) Mean() time.Duration {
	if h.total == 0 {
		return 0
	}
	return h.sum / time.Duration(h.total)
}

// Percentile returns the smallest value that p percent of the recorded
// values are at or below (to within the bucket's width).
func (h *Histogram) Percentile(p float64) time.Duration {
	if h.total == 0 {
		return 0
	}
	rank := uint64(math.Ceil(p / 100 * float64(h.total)))
	if rank < 1 {
		rank = 1
	}
	var seen uint64
	for i, c := range h.counts {
		seen += c
		if seen >= rank {
			v := time.Duration(bucketUpper(i)) * time.Microsecond
			// The answer can't be outside what was actually seen.
			return min(max(v, h.min), h.max)
		}
	}
	return h.max
}

// Merge adds another histogram's counts to this one (each worker keeps
// its own histogram, so recording needs no locking; they are merged at
// the end).
func (h *Histogram) Merge(o *Histogram) {
	if o.total == 0 {
		return
	}
	for i, c := range o.counts {
		h.counts[i] += c
	}
	if h.total == 0 || o.min < h.min {
		h.min = o.min
	}
	h.max = max(h.max, o.max)
	h.total += o.total
	h.sum += o.sum
}

// Bars groups the recorded values into n equal-width ranges between min
// and max, for drawing a text histogram.
func (h *Histogram) Bars(n int) []Bar {
	if h.total == 0 || n <= 0 {
		return nil
	}
	width := (h.max - h.min) / time.Duration(n)
	if width <= 0 {
		return []Bar{{From: h.min, To: h.max, Count: h.total}}
	}
	bars := make([]Bar, n)
	for i := range bars {
		bars[i].From = h.min + time.Duration(i)*width
		bars[i].To = bars[i].From + width
	}
	bars[n-1].To = h.max
	for i, c := range h.counts {
		if c == 0 {
			continue
		}
		v := time.Duration(bucketUpper(i)) * time.Microsecond
		v = min(max(v, h.min), h.max)
		j := min(int((v-h.min)/width), n-1)
		bars[j].Count += c
	}
	return bars
}

type Bar struct {
	From, To time.Duration
	Count    uint64
}
