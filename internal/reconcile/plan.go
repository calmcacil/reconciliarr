package reconcile

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/jellyfin"
	"github.com/calmcacil/reconciliarr/internal/model"
)

func (r *run) plan(ctx context.Context, inv inventory) ([]model.Plan, error) {
	var plans []model.Plan
	kinds := map[model.Kind]bool{}
	for _, lib := range inv.libs {
		if selected(r.Libraries, lib.Name) {
			for _, kind := range lib.Kinds {
				kinds[kind] = true
			}
		}
	}
	for _, c := range inv.records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		lib, item, why := inv.match(c, nil)
		// Reserve mapped owners even outside the requested filters. An excluded
		// item must not turn a competing AniList claim into a unique one.
		if why == "" && r.anime(lib) && r.mapping != nil {
			m := r.resolve(c.record, item)
			if item.Provider("AniList") == "" || wrongPrimary(c.record, item) {
				r.claims.add(m.ID, item)
			}
		}
		if !selected(r.Sources, c.record.Source) || !kinds[c.record.Kind] {
			continue
		}
		if len(r.Libraries) > 0 {
			lib, item, why = inv.match(c, r.Libraries)
			if lib.ID == "" && c.loc.path != "" {
				r.report.outside++
				continue
			}
		}
		field, id := c.record.Primary()
		d := model.Decision{Item: item, Field: field, Old: item.Provider(field), Reason: why}
		if id > 0 {
			d.New = strconv.FormatInt(id, 10)
		}
		p := model.Plan{Record: c.record, Library: lib, Path: cmp.Or(c.loc.path, c.record.Path, c.record.Directory), Primary: d}
		if why == "" {
			if err := r.primary(ctx, &p); err != nil {
				return nil, fmt.Errorf("%s record %d: %w", c.record.Source, c.record.ID, err)
			}
		}
		plans = append(plans, p)
	}
	slices.SortStableFunc(plans, func(a, b model.Plan) int {
		return cmp.Or(cmp.Compare(a.Library.Name, b.Library.Name), cmp.Compare(a.Path, b.Path), cmp.Compare(a.Record.Source, b.Record.Source), cmp.Compare(a.Record.ID, b.Record.ID))
	})
	for i, p := range plans {
		if !r.anime(p.Library) || p.Primary.Item.ID == "" {
			continue
		}
		decisions, err := r.enrichment(ctx, p, p.Primary.Item, r.seasons[p.Primary.Item.ID], p.Primary.Action == model.Rematch)
		if err != nil {
			return nil, fmt.Errorf("enrichment for item %s: %w", p.Primary.Item.ID, err)
		}
		plans[i].Enrichment = decisions
	}
	return plans, nil
}

func (r *run) primary(ctx context.Context, p *model.Plan) error {
	d := &p.Primary
	_, id := p.Record.Primary()
	if model.Positive(d.Old) == id {
		return nil
	}
	if why := r.blocked(d.Item); why != "" {
		d.Reason = why
		return nil
	}
	if d.Old == "" {
		item, err := r.jf.Item(ctx, d.Item.ID)
		if err != nil {
			return err
		}
		if !same(d.Item, item) {
			d.Reason = "Jellyfin item changed during planning"
			return nil
		}
		d.Item = item
		if why := jellyfin.Editable(item); why != "" {
			d.Reason = why
			return nil
		}
		if err := r.inspectTree(ctx, d); err != nil || d.Reason != "" {
			return err
		}
		d.Action = model.AddID
		return nil
	}
	if err := r.inspectTree(ctx, d); err != nil || d.Reason != "" {
		return err
	}
	var err error
	d.Match, d.Reason, err = r.jf.Search(ctx, p.Record.Kind, id)
	if err != nil {
		return fmt.Errorf("exact provider search: %w", err)
	}
	if d.Reason == "" {
		d.Action = model.Rematch
	}
	return nil
}

func (r *run) inspectTree(ctx context.Context, d *model.Decision) error {
	children, err := r.jf.Descendants(ctx, d.Item)
	if err != nil {
		return fmt.Errorf("read descendants: %w", err)
	}
	d.Children = children
	for _, child := range children {
		if why := r.blocked(child); why != "" {
			d.Reason = "descendant: " + why
			return nil
		}
	}
	return nil
}

func (r *run) blocked(i model.Item) model.Reason {
	if i.Skip != "" {
		return i.Skip
	}
	if i.Locked || len(i.LockedFields) > 0 {
		if r.Override {
			return "lock override unsupported: preservation unproven"
		}
		return "item or fields locked"
	}
	if i.Revision == "" {
		return "missing item revision"
	}
	return ""
}

func same(a, b model.Item) bool {
	return a.Revision == b.Revision && preserved(a, b)
}

func preserved(a, b model.Item) bool {
	return identity(a, b) && a.Propagated == b.Propagated && maps.Equal(a.Providers, b.Providers) && maps.Equal(a.Images, b.Images)
}

func identity(a, b model.Item) bool {
	return a.ID == b.ID && a.Path == b.Path && a.Kind == b.Kind && a.SeriesID == b.SeriesID && a.Number == b.Number && a.Locked == b.Locked && slices.Equal(a.LockedFields, b.LockedFields) && slices.Equal(a.Versions, b.Versions) && a.Skip == b.Skip
}

func wrongPrimary(rec model.Record, item model.Item) bool {
	key, id := rec.Primary()
	return item.Provider(key) != "" && model.Positive(item.Provider(key)) != id
}

func differing(before, after map[string]string) []string {
	keys := map[string]bool{}
	for k := range before {
		keys[k] = true
	}
	for k := range after {
		keys[k] = true
	}
	var result []string
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		old, ok := before[k]
		v, present := after[k]
		if old != v || ok != present {
			result = append(result, fmt.Sprintf("%s:%q->%q", k, old, v))
		}
	}
	return result
}

func (r *run) reportChanges(before, after model.Item) {
	if ids := differing(before.Providers, after.Providers); len(ids) > 0 {
		fmt.Fprintf(r.report.out, "  item=%q providers=%s\n", after.ID, strings.Join(ids, " "))
	}
	if images := differing(before.Images, after.Images); len(images) > 0 {
		fmt.Fprintf(r.report.out, "  item=%q images=%s\n", after.ID, strings.Join(images, " "))
	}
}
