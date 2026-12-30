package reconcile

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/calmcacil/reconciliarr/internal/jellyfin"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type owners map[model.AniList]map[model.ItemID]model.Item

func (o owners) add(id model.AniList, i model.Item) {
	if id <= 0 {
		return
	}
	if o[id] == nil {
		o[id] = make(map[model.ItemID]model.Item)
	}
	o[id][i.ID] = i
}

func (o owners) existing(i model.Item) {
	o.add(model.AniList(model.Positive(i.Provider("AniList"))), i)
}

func share(parent, child model.Item) bool {
	return parent.Kind == model.Series && child.Kind == model.Season && child.Number == 1 && child.SeriesID == parent.ID
}

func (o owners) conflict(id model.AniList, item model.Item) bool {
	for _, other := range o[id] {
		if other.ID != item.ID && !share(item, other) && !share(other, item) {
			return true
		}
	}
	return false
}

func (r *run) resolve(rec model.Record, item model.Item) model.Mapping {
	if r.mapping == nil {
		return model.Mapping{Reason: "mapping data unavailable"}
	}
	if item.Kind == model.Movie {
		return r.mapping.Movie(rec.TMDB)
	}
	if item.Kind == model.Season {
		if item.Number <= 0 {
			return model.Mapping{Reason: "special or unnumbered season"}
		}
		return r.mapping.Season(rec.TVDB, item.Number)
	}
	tmdb := rec.TMDB
	if model.Positive(item.Provider("Tvdb")) == int64(rec.TVDB) {
		secondary := model.TMDB(model.Positive(item.Provider("Tmdb")))
		if secondary > 0 && tmdb > 0 && tmdb != secondary {
			return model.Mapping{Reason: "conflicting TMDB evidence"}
		}
		if tmdb == 0 {
			tmdb = secondary
		}
	}
	return r.mapping.Series(rec.TVDB, tmdb)
}

func (r *run) enrichment(ctx context.Context, p model.Plan, item model.Item, seasons []model.Item, rematch bool) ([]model.Decision, error) {
	if !r.anime(p.Library) {
		return nil, nil
	}
	if p.Primary.Reason != "" {
		return []model.Decision{{Item: item, Field: "AniList", Reason: "primary not confirmed"}}, nil
	}
	seasons = slices.Clone(seasons)
	slices.SortFunc(seasons, func(a, b model.Item) int { return cmp.Or(cmp.Compare(a.Number, b.Number), cmp.Compare(a.ID, b.ID)) })
	var decisions []model.Decision
	for _, candidate := range append([]model.Item{item}, seasons...) {
		// Adding Tvdb does not retrospectively authenticate an existing Tmdb.
		evidence := candidate
		if candidate.Kind == model.Series && p.Primary.Action != "" {
			evidence = p.Primary.Item
		}
		m := r.resolve(p.Record, evidence)
		d := model.Decision{Item: candidate, Field: "AniList", Old: candidate.Provider("AniList"), Reason: m.Reason}
		if m.ID > 0 {
			d.New = strconv.FormatInt(int64(m.ID), 10)
		}
		switch {
		case r.claims.conflict(model.AniList(model.Positive(d.Old)), candidate):
			d.Reason = "duplicate existing AniList claim"
		case m.Reason != "":
		case m.ID <= 0:
			d.Reason = "no reciprocal mapping"
		case r.claims.conflict(m.ID, candidate):
			d.Reason = "duplicate AniList claim"
		case d.Old != "" && !rematch:
			if model.Positive(d.Old) != int64(m.ID) {
				d.Reason = "existing AniList mismatch; preserving"
			}
		case r.blocked(candidate) != "":
			d.Reason = r.blocked(candidate)
		default:
			supported, err := r.jf.SupportsAniList(ctx, candidate.ID)
			if err != nil {
				return nil, fmt.Errorf("metadata editor: %w", err)
			}
			if !supported {
				d.Reason = "AniList not supported by metadata editor"
				break
			}
			if candidate.Kind == model.Season {
				// An editor key alone cannot establish save/reload/refresh persistence.
				d.Reason = "season unsupported: persistence and images unproven"
				break
			}
			if !rematch && len(candidate.Raw) == 0 {
				detail, err := r.jf.Item(ctx, candidate.ID)
				if err != nil {
					return nil, err
				}
				if !same(candidate, detail) {
					d.Reason = "Jellyfin item changed during planning"
					break
				}
				d.Item = detail
			}
			if !rematch {
				d.Reason = jellyfin.Editable(d.Item)
				if d.Reason == "" {
					if err := r.inspectTree(ctx, &d); err != nil {
						return nil, err
					}
				}
			}
			if d.Reason == "" {
				d.Action = model.AddID
			}
		}
		decisions = append(decisions, d)
		if d.Action == model.AddID && r.cfg.AniList.Artwork == "prefer-anilist" && !r.replacesArtwork(p, candidate) {
			for _, kind := range []string{"Primary", "Banner"} {
				a := model.Decision{Field: kind, Item: d.Item, Old: d.Item.Images[kind], New: "AniList"}
				if p.Library.AniListFirst[candidate.Kind] {
					a.Action = model.Artwork
				} else {
					a.Reason = "AniList is not first enabled image provider"
				}
				decisions = append(decisions, a)
			}
		}
	}
	return decisions, nil
}
