package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/calmcacil/reconciliarr/internal/anibridge"
	"github.com/calmcacil/reconciliarr/internal/arr"
	"github.com/calmcacil/reconciliarr/internal/config"
	"github.com/calmcacil/reconciliarr/internal/httpapi"
	"github.com/calmcacil/reconciliarr/internal/jellyfin"
	"github.com/calmcacil/reconciliarr/internal/model"
)

var ErrSelection = errors.New("invalid selection")

type Options struct {
	Sources, Libraries  []string
	Apply, Override     bool
	RefreshChangedShows bool
}

type run struct {
	Options
	cfg       config.Config
	jf        *jellyfin.Client
	clients   map[string]*arr.Client
	mapping   *anibridge.Snapshot
	claims    owners
	seasons   map[model.ItemID][]model.Item
	refreshes *refreshState
	report    report
}

func Run(ctx context.Context, cfg config.Config, opt Options, out, diag io.Writer) error {
	r := run{Options: opt, cfg: cfg, clients: make(map[string]*arr.Client), claims: make(owners), seasons: make(map[model.ItemID][]model.Item), report: report{out: out}}
	if opt.RefreshChangedShows {
		r.refreshes = newRefreshState()
	}
	r.report.showRefresh = opt.RefreshChangedShows
	r.jf = jellyfin.New(httpapi.Jellyfin(cfg.Jellyfin.URL, cfg.Jellyfin.Key, opt.Apply))
	defer r.report.summary()
	if opt.Override {
		fmt.Fprintln(out, "lock override requested; unproven lock preservation blocks the operation")
	}
	for _, src := range cfg.Sources {
		r.clients[src.Name] = arr.New(httpapi.Arr(src.URL, src.Key), src.Name, src.Kind)
	}
	for _, name := range opt.Sources {
		if r.clients[name] == nil {
			return fmt.Errorf("%w: unknown source %q", ErrSelection, name)
		}
	}
	libs, err := r.jf.Libraries(ctx)
	if err != nil {
		return fmt.Errorf("Jellyfin libraries: %w", err)
	}
	eligible, err := r.selectLibraries(libs)
	if err != nil {
		return err
	}
	inv, err := r.inventory(ctx, libs)
	if err != nil {
		return fmt.Errorf("incomplete inventory: %w", err)
	}
	var datasetErr error
	if eligible {
		r.mapping, err = anibridge.Load(ctx, cfg.AniList.MappingPath)
		if err != nil {
			datasetErr = errors.New("run incomplete: AniBridge mapping unavailable")
			fmt.Fprintln(diag, "enrichment disabled:", err)
			if opt.Apply {
				return datasetErr
			}
		} else {
			fmt.Fprintf(out, "AniBridge schema=%q generated=%q sha256=%s\n", r.mapping.Schema, r.mapping.Generated, r.mapping.SHA256)
		}
	}
	plans, err := r.plan(ctx, inv)
	if err != nil {
		return fmt.Errorf("planning: %w", err)
	}
	if opt.Apply {
		err = r.apply(ctx, plans)
	} else {
		r.preview(plans)
	}
	if err == nil {
		err = ctx.Err()
	}
	return errors.Join(err, datasetErr)
}

func selected(names []string, name string) bool {
	return len(names) == 0 || slices.Contains(names, name)
}

func (r *run) anime(lib model.Library) bool {
	return r.cfg.AniList != nil && slices.Contains(r.cfg.AniList.Libraries, lib.Name)
}

func (r *run) selectLibraries(libs []model.Library) (bool, error) {
	var names []string
	names = append(names, r.Libraries...)
	if r.cfg.AniList != nil {
		names = append(names, r.cfg.AniList.Libraries...)
	}
	for _, name := range names {
		count := 0
		compatible := false
		for _, lib := range libs {
			if lib.Name == name {
				count++
				compatible = len(lib.Kinds) > 0
			}
		}
		if count != 1 || !compatible {
			return false, fmt.Errorf("%w: unknown, incompatible or ambiguous library %q", ErrSelection, name)
		}
	}
	eligible := false
	used := map[string]bool{}
	for _, lib := range libs {
		if !selected(r.Libraries, lib.Name) {
			continue
		}
		compatible := false
		for _, s := range r.cfg.Sources {
			if selected(r.Sources, s.Name) && slices.Contains(lib.Kinds, s.Kind) {
				compatible = true
				used[s.Name] = true
			}
		}
		if len(r.Libraries) > 0 && !compatible {
			return false, fmt.Errorf("%w: no selected source for library %q", ErrSelection, lib.Name)
		}
		eligible = eligible || compatible && r.anime(lib)
	}
	for _, name := range r.Sources {
		if !used[name] {
			return false, fmt.Errorf("%w: no selected library for source %q", ErrSelection, name)
		}
	}
	if len(used) == 0 {
		return false, fmt.Errorf("%w: no compatible libraries", ErrSelection)
	}
	return eligible, nil
}
