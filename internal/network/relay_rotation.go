package network

import (
	"context"
	"slices"
)

const relayStallThreshold = 2

// Only the first uninterrupted built-in block can monopolize the budget.
// Keep a separate cursor for necessary rotations. Scores and simple
// reordering must not advance it before a substitute actually sends.
type relayRotation struct {
	stalls int
	task   string
	tried  map[string]bool
}

// Removing a substitute does not invalidate the lead's rotation. Only
// crossing a user-defined boundary changes the applicable segment.
type relaySegment struct{ before, after string }

func relayBoundaries(order []string, id string) relaySegment {
	var segment relaySegment
	found := false
	for _, item := range order {
		if item == id {
			found = true
		} else if IsCustomRelay(item) {
			if found {
				segment.after = item
				break
			}
			segment.before = item
		}
	}
	return segment
}

func (s *Service) rotateLocked(stage *relayStage, sources []RelaySource) {
	if len(sources) < relayStallThreshold || IsCustomRelay(sources[firstIndex].ID) {
		return
	}
	lead := sources[firstIndex]
	index := slices.Index(stage.policy.RelayOrder, lead.ID)
	segment := stage.policy.RelayOrder[index:]
	if end := slices.IndexFunc(segment, IsCustomRelay); end >= firstIndex {
		segment = segment[:end]
	}
	var span int
	for _, source := range sources {
		if !slices.Contains(segment, source.ID) {
			break
		}
		span++
	}
	group := sources[:span]
	primary := s.relays[lead.ID]
	rotation := &primary.health.rotation
	var substitutes []RelaySource
	seen := map[string]bool{lead.Group: true}
	for _, src := range group {
		if !seen[src.Group] && !rotation.tried[src.Group] {
			substitutes = append(substitutes, src)
			seen[src.Group] = true
		}
	}
	if len(substitutes) == emptyCount {
		if len(rotation.tried) > emptyCount {
			rotation.tried = nil
			s.rotateLocked(stage, sources)
		}
		return
	}
	stage.lead = primary
	stage.segment = segment
	if rotation.stalls < relayStallThreshold {
		return
	}
	stage.rotating = true
	for i, src := range substitutes {
		pos := slices.Index(group, src)
		copy(group[i+indexStep:pos+indexStep], group[i:pos])
		group[i] = src
	}
}

// Record a stalled first choice, or progress through substitutes after a
// pre-send failure. Do not count caller cancellation or a busy slot.
func (s *Service) rotationResult(stage *relayStage, attempt *relayAttempt, sent bool, err error) {
	if stage.lead == nil || attempt == nil || !slices.Contains(stage.segment, attempt.src.ID) {
		return
	}
	// Without an extension or a later official route, the relay consumes
	// the parent setup clock itself. Only external cancellation is neutral.
	if cause := context.Cause(stage.parent); cause != nil && cause != errAssetSetupTimeout {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exitVersion != attempt.exit || s.relays[stage.lead.status.ID] != stage.lead || s.relays[attempt.src.ID] != attempt.state {
		return
	}
	h := &stage.lead.health
	rotation := &h.rotation
	if stage.rotating {
		if attempt.src.Group == stage.lead.status.Group {
			return
		}
		if sent {
			*rotation = relayRotation{}
			stage.rotating = false
			return
		}
		if err != nil {
			if rotation.tried == nil {
				rotation.tried = make(map[string]bool)
			}
			rotation.tried[attempt.src.Group] = true
		}
		return
	}
	if stage.lead != attempt.state || stage.starts != singleItem || h.settled >= attempt.number {
		return
	}
	if err != nil {
		if rotation.task != attempt.task || attempt.task == emptyString {
			rotation.stalls++
			rotation.task = attempt.task
		}
		h.settled = attempt.number
	} else {
		*rotation = relayRotation{}
	}
}
