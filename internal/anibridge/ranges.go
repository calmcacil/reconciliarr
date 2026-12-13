package anibridge

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/model"
)

// Keep raw source and target text: unsupported mappings are evidence of a
// possible competing cut, never evidence in favor of that cut.
type ranges map[string]string

type span struct{ first, last int64 }

const (
	openEnd                  = math.MaxInt64
	unsupported model.Reason = "unsupported episode range or ratio"
	gap         model.Reason = "season mapping has gaps or overlaps"
)

func parseSpan(raw string) (span, bool) {
	a, b, interval := strings.Cut(raw, "-")
	start, err := strconv.ParseUint(a, 10, 31)
	if err != nil || start == 0 {
		return span{}, false
	}
	r := span{int64(start), int64(start)}
	if interval {
		if b == "" {
			r.last = openEnd
		} else {
			end, err := strconv.ParseUint(b, 10, 31)
			if err != nil || end < start {
				return span{}, false
			}
			r.last = int64(end)
		}
	}
	return r, true
}

func (s *Snapshot) observe(show descriptor, text string) {
	r, ok := parseSpan(text)
	if !ok {
		// With an unknown extent, even a finite contiguous match may be partial.
		s.lastEpisode[show] = -1
	} else if last := s.lastEpisode[show]; last >= 0 && r.last > last {
		s.lastEpisode[show] = r.last
	}
}

// episode finds one unambiguous, unit-stride pair without expanding ranges.
// Zero with no reason means the edge does not cover the requested episode.
func (pairs ranges) episode(number int64) (int64, model.Reason) {
	if len(pairs) == 0 {
		return 0, unsupported
	}
	var match int64
	var count int
	var invalid bool
	for src, dst := range pairs {
		a, ok := parseSpan(src)
		if !ok {
			return 0, unsupported
		}
		b, ok := parseSpan(dst)
		if !ok || (a.last != openEnd || b.last != openEnd) && a.last-a.first != b.last-b.first {
			invalid = true
		}
		if number >= a.first && number <= a.last {
			count++
			match = b.first + (number - a.first)
		}
	}
	if count > 1 {
		return 0, "overlapping episode mappings"
	}
	if count == 1 && invalid {
		return 0, unsupported
	}
	return match, ""
}

// Seasons lack an independent opening witness. Require continuous identity
// ranges in both directions, allowing equivalent segment boundaries.
func (pairs ranges) fullSeason() (int64, model.Reason) {
	if len(pairs) == 0 {
		return 0, "no full-season episode evidence"
	}
	spans := make([]span, 0, len(pairs))
	for src, dst := range pairs {
		a, ok := parseSpan(src)
		b, valid := parseSpan(dst)
		if !ok || !valid {
			return 0, unsupported
		}
		if a != b {
			return 0, "season episode offset or split requires independent evidence"
		}
		spans = append(spans, a)
	}
	slices.SortFunc(spans, func(a, b span) int { return int(a.first - b.first) })
	var last int64
	for _, r := range spans {
		if last == openEnd || r.first != last+1 {
			return 0, gap
		}
		last = r.last
	}
	return last, ""
}
