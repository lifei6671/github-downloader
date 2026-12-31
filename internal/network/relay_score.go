package network

import (
	"cmp"
	"slices"
	"time"
)

type remainingSize uint8

const (
	remainingUnknown remainingSize = iota
	remainingSmall
	remainingLarge
	sampleWindow      = 30 * time.Minute
	sampleLimit       = 20
	sampleMinimum     = 5
	throughputMinimum = 1 << 20
	largeRemaining    = 8 << 20
	reliabilityBands  = 20
	speedBands        = 10
)

type relaySample struct {
	at                       time.Time
	class                    remainingSize
	resume, success, limited bool
	bytes                    int64
	readTime, first          time.Duration
}

func sampleClass(size, offset int64) remainingSize {
	switch {
	case size <= emptyCount:
		return remainingUnknown
	case size-offset < largeRemaining:
		return remainingSmall
	default:
		return remainingLarge
	}
}

func (h *relayHealth) observe(sample relaySample, outcome RelayOutcome, now time.Time) {
	if sample.at.Before(now.Add(-sampleWindow)) {
		return
	}
	sample.success = outcome == RelayVerified
	h.samples = slices.DeleteFunc(h.samples, func(old relaySample) bool { return old.at.Before(now.Add(-sampleWindow)) })
	h.samples = append(h.samples, sample)
	if len(h.samples) > sampleLimit {
		var count, oldest int
		for i, old := range h.samples {
			if old.class != sample.class || old.resume != sample.resume {
				continue
			}
			if count == emptyCount || old.at.Before(h.samples[oldest].at) {
				oldest = i
			}
			count++
		}
		if count > sampleLimit {
			h.samples = slices.Delete(h.samples, oldest, oldest+singleItem)
		}
	}
}

type siteScore struct {
	source      RelaySource
	reliability int
	speed       float64
	band        int
}

func (h *relayHealth) score(src RelaySource, class remainingSize, resume bool, now time.Time) (siteScore, bool) {
	var total, success int
	var speeds []float64
	for _, sample := range h.samples {
		if sample.at.Before(now.Add(-sampleWindow)) || sample.class != class || sample.resume != resume {
			continue
		}
		total++
		if !sample.success {
			continue
		}
		success++
		if class != remainingLarge && sample.first > noDelay {
			speeds = append(speeds, sample.first.Seconds())
		}
		if class == remainingLarge && !sample.limited && sample.bytes >= throughputMinimum && sample.readTime > noDelay {
			speeds = append(speeds, float64(sample.bytes)/sample.readTime.Seconds())
		}
	}
	if total < sampleMinimum {
		return siteScore{}, false
	}
	score := siteScore{source: src, reliability: success * reliabilityBands / total}
	if len(speeds) >= sampleMinimum {
		slices.Sort(speeds)
		middle := len(speeds) / connectionBudgetDivisor
		score.speed = (speeds[middle] + speeds[(len(speeds)-singleItem)/connectionBudgetDivisor]) / connectionBudgetDivisor
	}
	return score, true
}

// Compute the entire proposal once, before attempting to acquire a slot.
// Disabled or cooling custom choices still delimit their original segments.
func (s *Service) rankLocked(sources []RelaySource, stage *relayStage) []RelaySource {
	ranked := slices.Clone(sources)
	class := sampleClass(stage.policy.Size, stage.policy.Offset)
	now := time.Now()
	start := firstIndex
	for _, id := range stage.policy.RelayOrder {
		if !IsCustomRelay(id) {
			continue
		}
		end := start
		for end < len(sources) && slices.Index(stage.policy.RelayOrder, sources[end].ID) < slices.Index(stage.policy.RelayOrder, id) {
			end++
		}
		if end > start {
			if s.rankSegmentLocked(ranked[start:end], class, stage.resume, now) && start == firstIndex && stage.policy.Round.Static == emptyString {
				stage.policy.Round.Comparable = true
			}
		}
		start = end
		if start < len(sources) && sources[start].ID == id {
			start++
		}
	}
	if start < len(sources) {
		if s.rankSegmentLocked(ranked[start:], class, stage.resume, now) && start == firstIndex && stage.policy.Round.Static == emptyString {
			stage.policy.Round.Comparable = true
		}
	}
	return ranked
}

func (s *Service) rankSegmentLocked(sources []RelaySource, class remainingSize, resume bool, now time.Time) bool {
	var scores []siteScore
	var positions []int
	groups := make(map[string]bool)
	best := make(map[int]float64)
	incomplete := make(map[int]bool)
	for i, src := range sources {
		score, ok := s.relays[src.ID].health.score(src, class, resume, now)
		if !ok {
			continue
		}
		groups[src.Group] = true
		positions = append(positions, i)
		scores = append(scores, score)
		previous := best[score.reliability]
		if score.speed == noLatency {
			incomplete[score.reliability] = true
		}
		if previous == noLatency || class == remainingLarge && score.speed > previous || class != remainingLarge && score.speed < previous {
			best[score.reliability] = score.speed
		}
	}
	if len(groups) <= singleItem {
		return false
	}
	for i, score := range scores {
		if incomplete[score.reliability] {
			continue
		}
		fastest := best[score.reliability]
		delta := score.speed - fastest
		if class == remainingLarge {
			delta = -delta
		}
		scores[i].band = int(delta * speedBands / fastest)
	}
	slices.SortStableFunc(scores, func(a, b siteScore) int {
		if a.reliability != b.reliability {
			return cmp.Compare(b.reliability, a.reliability)
		}
		return cmp.Compare(a.band, b.band)
	})
	for i, pos := range positions {
		sources[pos] = scores[i].source
	}
	return true
}
