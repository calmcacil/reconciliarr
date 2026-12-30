package reconcile

import (
	"context"
	"errors"
	"fmt"

	"github.com/calmcacil/reconciliarr/internal/jellyfin"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type refreshCandidate struct {
	plan          model.Plan
	item          model.Item
	children      []model.Item
	childrenKnown bool
	seasons       []model.Item
}

func (c *refreshCandidate) recordSeason(item model.Item) {
	found := false
	for i := range c.seasons {
		if c.seasons[i].ID == item.ID {
			c.seasons[i] = item
			found = true
			break
		}
	}
	if !found {
		c.seasons = append(c.seasons, item)
	}
	for i := range c.children {
		if c.children[i].ID == item.ID {
			c.children[i] = item
			return
		}
	}
}

type refreshState struct {
	order     []model.ItemID
	byID      map[model.ItemID]*refreshCandidate
	rematched map[model.ItemID]bool
}

func newRefreshState() *refreshState {
	return &refreshState{
		byID:      make(map[model.ItemID]*refreshCandidate),
		rematched: make(map[model.ItemID]bool),
	}
}

func (s *refreshState) recordRematch(item model.Item) {
	if item.Kind != model.Series {
		return
	}
	s.rematched[item.ID] = true
	delete(s.byID, item.ID)
}

func (s *refreshState) recordAdd(p model.Plan, item model.Item, children []model.Item) {
	switch item.Kind {
	case model.Series:
		if s.rematched[item.ID] {
			return
		}
		if candidate := s.byID[item.ID]; candidate != nil {
			candidate.item = item
			candidate.children = children
			candidate.childrenKnown = true
			return
		}
		s.byID[item.ID] = &refreshCandidate{plan: p, item: item, children: children, childrenKnown: true}
		s.order = append(s.order, item.ID)
	case model.Season:
		// A season edit may only refresh its verified parent series. No season
		// writes are enabled by this path.
		if item.SeriesID == "" || s.rematched[item.SeriesID] {
			return
		}
		parent := s.byID[item.SeriesID]
		if parent == nil {
			if p.Primary.Item.Kind != model.Series || p.Primary.Item.ID != item.SeriesID {
				return
			}
			parent = &refreshCandidate{plan: p, item: p.Primary.Item}
			s.byID[item.SeriesID] = parent
			s.order = append(s.order, item.SeriesID)
		}
		parent.recordSeason(item)
	}
}

func (r *run) replacesArtwork(p model.Plan, item model.Item) bool {
	return r.RefreshChangedShows && p.Primary.Action != model.Rematch && item.Kind == model.Series
}

func (r *run) trackVerified(p model.Plan, d model.Decision, result model.Readback) {
	if r.refreshes == nil || result.Err != nil {
		return
	}
	switch d.Action {
	case model.Rematch:
		r.refreshes.recordRematch(result.Item)
	case model.AddID:
		r.refreshes.recordAdd(p, result.Item, result.Children)
	}
}

func (r *run) previewRefreshes(plans []model.Plan) []refreshCandidate {
	state := newRefreshState()
	for _, p := range plans {
		switch p.Primary.Action {
		case model.Rematch:
			state.recordRematch(p.Primary.Item)
		case model.AddID:
			state.recordAdd(p, p.Primary.Item, p.Primary.Children)
		}
		for _, d := range p.Enrichment {
			if d.Action == model.AddID {
				state.recordAdd(p, d.Item, d.Children)
			}
		}
	}
	var result []refreshCandidate
	for _, id := range state.order {
		if state.rematched[id] {
			continue
		}
		if candidate := state.byID[id]; candidate != nil {
			result = append(result, *candidate)
		}
	}
	return result
}

func (r *run) refreshChanged(ctx context.Context, halt error) error {
	if r.refreshes == nil {
		return halt
	}
	for _, id := range r.refreshes.order {
		candidate := r.refreshes.byID[id]
		if candidate == nil || r.refreshes.rematched[id] {
			continue
		}
		if halt == nil {
			halt = ctx.Err()
		}
		if halt != nil {
			r.report.refresh(candidate.plan, candidate.item, unattempted, "run halted")
			continue
		}
		status, reason, err := r.refreshOne(ctx, candidate.plan, candidate)
		r.report.refresh(candidate.plan, candidate.item, status, reason)
		if err != nil && halt == nil {
			halt = err
		}
	}
	return halt
}

func (r *run) refreshOne(ctx context.Context, p model.Plan, candidate *refreshCandidate) (outcome, string, error) {
	item, why, err := r.recheck(ctx, p, model.Decision{Item: candidate.item})
	if err != nil {
		if ctx.Err() != nil {
			return unattempted, "run halted", ctx.Err()
		}
		return failed, err.Error(), err
	}
	if why != "" {
		return skipped, string(why), nil
	}
	children, err := r.jf.Descendants(ctx, item)
	if err != nil {
		if ctx.Err() != nil {
			return unattempted, "run halted", ctx.Err()
		}
		err = fmt.Errorf("recheck descendants: %w", err)
		return failed, err.Error(), err
	}
	for _, season := range candidate.seasons {
		found := false
		for _, child := range children {
			if child.ID != season.ID {
				continue
			}
			found = true
			if !same(season, child) {
				return skipped, "edited season changed", nil
			}
			break
		}
		if !found {
			return skipped, "edited season missing from descendants", nil
		}
	}
	if candidate.childrenKnown && !treeMatches(candidate.children, children, same) {
		return skipped, "descendants changed", nil
	}
	for _, child := range children {
		if why := r.blocked(child); why != "" {
			return skipped, "descendant: " + string(why), nil
		}
	}
	if err := ctx.Err(); err != nil {
		return unattempted, "run halted", err
	}
	if err := r.jf.RefreshShow(ctx, item.ID); err != nil {
		if errors.Is(err, jellyfin.ErrRefreshUncertain) {
			return uncertain, err.Error(), err
		}
		return failed, err.Error(), err
	}
	return queued, "accepted by Jellyfin; refresh remains queued", nil
}
