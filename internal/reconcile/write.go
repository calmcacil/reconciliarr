package reconcile

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/calmcacil/reconciliarr/internal/jellyfin"
	"github.com/calmcacil/reconciliarr/internal/model"
)

// change is the only dispatch point. One invocation can issue at most one write.
func (r *run) change(ctx context.Context, p model.Plan, d model.Decision, image model.Image) (model.Readback, model.Reason) {
	var result model.Readback
	var watch string
	if d.Action == model.Rematch {
		var err error
		watch, err = r.jf.Watch(ctx, append([]model.Item{d.Item}, d.Children...))
		if err != nil {
			return model.Readback{Err: fmt.Errorf("capture watch state: %w", err)}, ""
		}
	}
	if d.Action == model.Rematch || d.Action == model.AddID {
		children, err := r.jf.Descendants(ctx, d.Item)
		if err != nil {
			return model.Readback{Err: err}, ""
		}
		if !treeMatches(d.Children, children, same) {
			return result, "descendants changed"
		}
	}
	before, why, err := r.recheck(ctx, p, d)
	if err != nil || why != "" {
		return model.Readback{Err: err}, why
	}
	if err := ctx.Err(); err != nil {
		return model.Readback{Err: err}, ""
	}
	switch d.Action {
	case model.AddID:
		if why := jellyfin.Editable(before); why != "" {
			return result, why
		}
		if before.Provider(d.Field) != "" {
			return result, "provider already present"
		}
		err = r.jf.AddID(ctx, before, d.Field, d.New)
	case model.Rematch:
		err = r.jf.Rematch(ctx, before.ID, d.Match)
	case model.Artwork:
		err = r.jf.Download(ctx, before.ID, image)
	default:
		return model.Readback{Err: errors.New("unknown action")}, ""
	}
	// Even a lost response or interrupt can mean a committed edit. Only the
	// read-back may outlive cancellation; a failed dispatch still halts the run.
	readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	result = r.readback(readCtx, before, d, watch)
	if err != nil {
		result.Err = errors.Join(fmt.Errorf("write outcome uncertain: %w", err), result.Err)
	}
	if result.Err != nil {
		result.Err = fmt.Errorf("item %s: %w; inspect before resuming", before.ID, result.Err)
	}
	return result, ""
}

func (r *run) readback(ctx context.Context, before model.Item, d model.Decision, watch string) model.Readback {
	after, err := r.jf.Item(ctx, before.ID)
	if err != nil {
		return model.Readback{Err: fmt.Errorf("read-back: %w", err)}
	}
	result := model.Readback{Item: after}
	r.reportChanges(before, after)
	switch d.Action {
	case model.AddID:
		result.Err = jellyfin.VerifyEdit(before, after, d.Field, d.New)
		if result.Err == nil && before.Kind == model.Series {
			result.Children, result.Err = r.jf.Descendants(ctx, after)
			if result.Err == nil && !treeMatches(d.Children, result.Children, preserved) {
				result.Err = errors.New("descendant metadata, identity or locks changed during ID edit")
			}
		}
	case model.Artwork:
		tag := after.Images[d.Field]
		if !identity(before, after) || !maps.Equal(before.Providers, after.Providers) || tag == "" || tag == before.Images[d.Field] {
			result.Err = errors.New("image replacement or item preservation unverified")
		}
	case model.Rematch:
		result.Children, result.Err = r.jf.Descendants(ctx, after)
		if result.Err == nil {
			result.Err = r.verifyRematch(ctx, d, result, watch)
		}
	}
	if result.Err != nil && d.Action != model.Artwork {
		result.Err = fmt.Errorf("observed %s=%q: %w", d.Field, after.Provider(d.Field), result.Err)
	}
	return result
}

func treeMatches(before, after []model.Item, match func(model.Item, model.Item) bool) bool {
	if len(before) != len(after) {
		return false
	}
	byID := make(map[model.ItemID]model.Item, len(before))
	for _, i := range before {
		byID[i.ID] = i
	}
	for _, i := range after {
		old, ok := byID[i.ID]
		if !ok || !match(old, i) {
			return false
		}
		delete(byID, i.ID)
	}
	return len(byID) == 0
}

func (r *run) verifyRematch(ctx context.Context, d model.Decision, result model.Readback, watch string) error {
	if !treeMatches(d.Children, result.Children, func(a, b model.Item) bool { r.reportChanges(a, b); return identity(a, b) }) {
		return errors.New("rematch changed descendant identity, membership or locks")
	}
	if !identity(d.Item, result.Item) || model.Positive(result.Item.Provider(d.Field)) != model.Positive(d.New) {
		return errors.New("rematch identity, path or locks unverified")
	}
	state, err := r.jf.Watch(ctx, append([]model.Item{result.Item}, result.Children...))
	if err != nil {
		return fmt.Errorf("verify watch state: %w", err)
	}
	if watch == "" || state != watch {
		return errors.New("watch state changed or unavailable")
	}
	return nil
}
