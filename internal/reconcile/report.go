package reconcile

import (
	"fmt"
	"io"

	"github.com/calmcacil/reconciliarr/internal/model"
)

type outcome int

const (
	correct outcome = iota
	proposed
	verified
	skipped
	failed
	unattempted
	queued
	uncertain
)

var labels = [...]string{"correct", "proposed", "verified", "skipped", "failed", "unattempted", "queued", "uncertain"}

type report struct {
	out         io.Writer
	outside     int
	showRefresh bool
	counts      [3][len(labels)]int
}

const (
	primary        = 0
	enrichment     = 1
	refreshSection = 2
)

var sections = [...]string{"primary", "enrichment", "refresh"}

func (rep *report) summary() {
	if rep.outside > 0 {
		fmt.Fprintf(rep.out, "outside selected roots=%d\n", rep.outside)
	}
	for s := primary; s <= enrichment; s++ {
		fmt.Fprint(rep.out, sections[s])
		for i := correct; i <= unattempted; i++ {
			fmt.Fprintf(rep.out, " %s=%d", labels[i], rep.counts[s][i])
		}
		fmt.Fprintln(rep.out)
	}
	if rep.showRefresh {
		fmt.Fprint(rep.out, sections[refreshSection])
		for _, i := range [...]outcome{proposed, queued, skipped, failed, uncertain, unattempted} {
			fmt.Fprintf(rep.out, " %s=%d", labels[i], rep.counts[refreshSection][i])
		}
		fmt.Fprintln(rep.out)
	}
}

func describe(d model.Decision) string {
	switch d.Action {
	case model.Rematch:
		return "exact provider match; replace metadata and images"
	case model.Artwork:
		return "download if available after AniList addition"
	case model.AddID:
		if d.Field == "AniList" {
			return "reciprocal mapping; add only if absent after primary verification"
		}
		return "missing primary ID; no refresh"
	}
	return string(d.Reason)
}

func (rep *report) refresh(p model.Plan, item model.Item, status outcome, reason string) {
	rep.counts[refreshSection][status]++
	if reason == "" {
		reason = "Jellyfin refresh of metadata and eligible artwork using configured providers"
	}
	artwork := "not_requested"
	switch status {
	case proposed:
		artwork = "proposed"
	case queued:
		artwork = "pending"
	case uncertain:
		artwork = "unknown"
	}
	fmt.Fprintf(rep.out, "%s %s source=%q record=%d library=%q path=%q item=%q artwork=%s reason=%q\n",
		sections[refreshSection], labels[status], p.Record.Source, p.Record.ID, p.Library.Name, p.Path, item.ID, artwork, reason)
}

func (rep *report) record(section int, p model.Plan, d model.Decision, status outcome, reason string) {
	rep.counts[section][status]++
	if status == correct {
		return
	}
	if reason == "" {
		reason = describe(d)
		if rep.showRefresh && d.Action == model.AddID && d.Field != "AniList" {
			reason = "missing primary ID; add without replacing metadata"
		}
	}
	fmt.Fprintf(rep.out, "%s %s source=%q record=%d library=%q path=%q item=%q field=%q old=%q new=%q reason=%q",
		sections[section], labels[status], p.Record.Source, p.Record.ID, p.Library.Name, p.Path, d.Item.ID, d.Field, d.Old, d.New, reason)
	if d.Item.Kind == model.Season {
		fmt.Fprintf(rep.out, " season=%d", d.Item.Number)
	}
	fmt.Fprintln(rep.out)
	if d.Action == model.Rematch {
		fmt.Fprintf(rep.out, "  match=%q result_ids=%q at_risk=%q descendants=%d\n", d.Match.Name, d.Match.Providers, d.Item.Providers, len(d.Children))
		for _, child := range d.Children {
			fmt.Fprintf(rep.out, "  %s item=%q path=%q at_risk=%q\n", child.Kind, child.ID, child.Path, child.Providers)
		}
	}
}

func (rep *report) decision(section int, p model.Plan, d model.Decision, pending outcome, reason string) {
	switch {
	case d.Reason != "":
		rep.record(section, p, d, skipped, "")
	case d.Action == "":
		rep.record(section, p, d, correct, "")
	default:
		rep.record(section, p, d, pending, reason)
	}
}

func (r *run) preview(plans []model.Plan) {
	for _, p := range plans {
		r.report.decision(primary, p, p.Primary, proposed, "")
		for _, d := range p.Enrichment {
			r.report.decision(enrichment, p, d, proposed, "")
		}
	}
	if r.RefreshChangedShows {
		for _, candidate := range r.previewRefreshes(plans) {
			r.report.refresh(candidate.plan, candidate.item, proposed, "")
		}
	}
}
