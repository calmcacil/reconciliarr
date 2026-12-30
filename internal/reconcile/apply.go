package reconcile

import (
	"context"
	"errors"
	"fmt"

	"github.com/calmcacil/reconciliarr/internal/httpapi"
	"github.com/calmcacil/reconciliarr/internal/model"
)

func (r *run) apply(ctx context.Context, plans []model.Plan) error {
	var halt error
	for _, p := range plans {
		if halt == nil {
			halt = ctx.Err()
		}
		if halt != nil {
			r.report.decision(primary, p, p.Primary, unattempted, "run halted")
			r.remaining(p, p.Enrichment, unattempted, "run halted")
			continue
		}
		halt = r.applyItem(ctx, p)
	}
	return r.refreshChanged(ctx, halt)
}

func (r *run) remaining(p model.Plan, ds []model.Decision, status outcome, reason string) {
	for _, d := range ds {
		r.report.decision(enrichment, p, d, status, reason)
	}
}

func (r *run) applyItem(ctx context.Context, p model.Plan) error {
	decisions := p.Enrichment
	if p.Primary.Action == "" {
		r.report.decision(primary, p, p.Primary, skipped, "")
	} else {
		result, why := r.change(ctx, p, p.Primary, model.Image{})
		if result.Err != nil {
			r.report.record(primary, p, p.Primary, failed, result.Err.Error())
			r.remaining(p, decisions, unattempted, "primary unverified")
			return result.Err
		}
		if why != "" {
			r.report.record(primary, p, p.Primary, skipped, string(why))
			r.remaining(p, decisions, skipped, "primary drifted")
			return nil
		}
		r.report.record(primary, p, p.Primary, verified, "")
		r.trackVerified(p, p.Primary, result)
		r.claims.existing(result.Item)
		var seasons []model.Item
		for _, child := range result.Children {
			if child.Kind == model.Season && child.SeriesID == result.Item.ID {
				seasons = append(seasons, child)
				r.claims.existing(child)
			}
		}
		fresh, err := r.enrichment(ctx, p, result.Item, seasons, false)
		if err != nil {
			r.remaining(p, decisions, unattempted, "replanning failed")
			return fmt.Errorf("replan enrichment for %s: %w", result.Item.ID, err)
		}
		decisions = fresh
	}
	return r.additions(ctx, p, decisions)
}

func (r *run) additions(ctx context.Context, p model.Plan, ds []model.Decision) error {
	var current model.Item
	var images []model.Image
	for index, d := range ds {
		if d.Action == "" {
			r.report.decision(enrichment, p, d, skipped, "")
			continue
		}
		var image model.Image
		if d.Action == model.Artwork {
			d.Item = current
			d.Old = current.Images[d.Field]
			if images == nil {
				available, err := r.jf.Images(ctx, current.ID)
				if err != nil {
					r.report.record(enrichment, p, d, failed, "image lookup failed")
					r.remaining(p, ds[index+1:], unattempted, "image lookup failed")
					return fmt.Errorf("AniList images: %w", err)
				}
				images = append([]model.Image{}, available...)
			}
			for _, im := range images {
				if im.Type == d.Field {
					image = im
					break
				}
			}
			if image.URL == "" {
				r.report.record(enrichment, p, d, skipped, "AniList image unavailable; keeping existing image")
				continue
			}
		}
		result, why := r.change(ctx, p, d, image)
		if result.Err != nil {
			r.report.record(enrichment, p, d, failed, result.Err.Error())
			r.remaining(p, ds[index+1:], unattempted, "run halted")
			return result.Err
		}
		if why != "" {
			r.report.record(enrichment, p, d, skipped, string(why))
			r.remaining(p, ds[index+1:], skipped, "item drifted")
			return nil
		}
		current = result.Item
		r.claims.existing(current)
		if d.Action == model.Artwork {
			d.New = current.Images[d.Field]
		}
		r.report.record(enrichment, p, d, verified, "")
		r.trackVerified(p, d, result)
	}
	return nil
}

func (r *run) recheck(ctx context.Context, p model.Plan, d model.Decision) (model.Item, model.Reason, error) {
	if d.Field == "AniList" && r.claims.conflict(model.AniList(model.Positive(d.New)), d.Item) {
		return model.Item{}, "competing AniList claim after repair", nil
	}
	if d.Action == model.Artwork {
		libs, err := r.jf.Libraries(ctx)
		if err != nil {
			return model.Item{}, "", err
		}
		first := false
		for _, lib := range libs {
			if lib.ID == p.Library.ID && lib.Name == p.Library.Name && contains(lib, location{d.Item.Kind, p.Path}) {
				first = lib.AniListFirst[d.Item.Kind]
				break
			}
		}
		if !first {
			return model.Item{}, "library or image priority changed", nil
		}
	}
	row, err := r.clients[p.Record.Source].Record(ctx, p.Record.ID)
	if errors.Is(err, httpapi.ErrNotFound) {
		return model.Item{}, "source no longer available", nil
	}
	if err != nil {
		return model.Item{}, "", fmt.Errorf("recheck source: %w", err)
	}
	if row != p.Record {
		return model.Item{}, "source record changed", nil
	}
	item, err := r.jf.Item(ctx, d.Item.ID)
	if errors.Is(err, httpapi.ErrNotFound) {
		return model.Item{}, "Jellyfin item no longer available", nil
	}
	if err != nil {
		return model.Item{}, "", fmt.Errorf("recheck Jellyfin item: %w", err)
	}
	if !same(item, d.Item) {
		return item, "Jellyfin item changed", nil
	}
	return item, r.blocked(item), nil
}
