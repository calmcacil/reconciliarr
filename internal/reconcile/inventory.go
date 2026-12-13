package reconcile

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/config"
	"github.com/calmcacil/reconciliarr/internal/mediapath"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type location struct {
	kind model.Kind
	path string
}
type target struct {
	lib  model.Library
	item model.Item
}
type claim struct {
	record model.Record
	loc    location
	reason model.Reason
}
type inventory struct {
	libs        []model.Library
	records     []claim
	sources     map[location]int
	items       map[location][]target
	memberships map[model.ItemID]int
}

func sourcePath(record model.Record, rewrite *config.Rewrite) (string, model.Reason) {
	s, ok := mediapath.Clean(record.Path)
	if !ok || record.Kind == model.Movie && (s == "/" || strings.HasSuffix(record.Path, "/")) {
		return "", "invalid absolute media path"
	}
	if rewrite == nil {
		return s, ""
	}
	if !mediapath.Under(s, rewrite.From) || record.Kind == model.Movie && s == rewrite.From {
		return "", "outside rewrite prefix"
	}
	return path.Join(rewrite.To, strings.TrimPrefix(s, rewrite.From)), ""
}

func (r *run) inventory(ctx context.Context, libs []model.Library) (inventory, error) {
	inv := inventory{libs: libs, sources: make(map[location]int), items: make(map[location][]target), memberships: make(map[model.ItemID]int)}
	for _, src := range r.cfg.Sources {
		records, err := r.clients[src.Name].Inventory(ctx)
		if err != nil {
			return inv, fmt.Errorf("source %q: %w", src.Name, err)
		}
		for _, rec := range records {
			p, why := sourcePath(rec, src.Rewrite)
			loc := location{rec.Kind, p}
			if p != "" {
				inv.sources[loc]++
			}
			if rec.Skip != "" {
				why = rec.Skip
			}
			inv.records = append(inv.records, claim{rec, loc, why})
		}
	}
	for _, lib := range libs {
		if len(lib.Kinds) == 0 {
			continue
		}
		items, err := r.jf.Inventory(ctx, lib)
		if err != nil {
			return inv, fmt.Errorf("library %q: %w", lib.Name, err)
		}
		for _, item := range items {
			inv.memberships[item.ID]++
			r.claims.existing(item)
			if item.Kind == model.Season {
				r.seasons[item.SeriesID] = append(r.seasons[item.SeriesID], item)
				continue
			}
			// A second version must block both its own path and the main path.
			seen := map[string]bool{}
			for _, raw := range append([]string{item.Path}, item.Versions...) {
				p, ok := mediapath.Clean(raw)
				if !ok || seen[p] {
					continue
				}
				seen[p] = true
				key := location{item.Kind, p}
				inv.items[key] = append(inv.items[key], target{lib, item})
			}
		}
	}
	return inv, nil
}

func contains(lib model.Library, loc location) bool {
	if loc.path == "" || !slices.Contains(lib.Kinds, loc.kind) {
		return false
	}
	for _, root := range lib.Roots {
		if mediapath.Under(loc.path, root) {
			return true
		}
	}
	return false
}

func (inv inventory) match(c claim, filters []string) (model.Library, model.Item, model.Reason) {
	var scope []model.Library
	for _, lib := range inv.libs {
		if contains(lib, c.loc) {
			scope = append(scope, lib)
		}
	}
	var lib model.Library
	for _, candidate := range scope {
		if selected(filters, candidate.Name) {
			lib = candidate
			break
		}
	}
	if c.reason != "" {
		return lib, model.Item{}, c.reason
	}
	if lib.ID == "" {
		return lib, model.Item{}, "outside selected library roots"
	}
	hits := inv.items[c.loc]
	switch {
	case len(scope) > 1:
		return lib, model.Item{}, "overlapping library roots"
	case inv.sources[c.loc] != 1:
		return lib, model.Item{}, "multiple source claims"
	case len(hits) == 0:
		return lib, model.Item{}, "missing from Jellyfin"
	case len(hits) > 1 || hits[0].lib.ID != lib.ID || inv.memberships[hits[0].item.ID] != 1:
		return lib, model.Item{}, "multiple or conflicting Jellyfin claims"
	}
	item := hits[0].item
	if item.Skip != "" {
		return lib, item, item.Skip
	}
	if item.Kind == model.Movie && !singleMovie(item, c.loc.path) {
		return lib, item, "multiple or unresolved movie versions"
	}
	return lib, item, ""
}

func singleMovie(item model.Item, expected string) bool {
	p, ok := mediapath.Clean(item.Path)
	if !ok || p != expected || len(item.Versions) != 1 {
		return false
	}
	file, ok := mediapath.Clean(item.Versions[0])
	return ok && file == expected
}
