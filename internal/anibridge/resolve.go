package anibridge

import (
	"fmt"
	"slices"

	"github.com/calmcacil/reconciliarr/internal/model"
)

type opening struct {
	entry   descriptor
	episode int64
	reason  model.Reason
}

const missingReverse model.Reason = "missing reverse mapping"

func skip(reason model.Reason) model.Mapping {
	return model.Mapping{Reason: reason}
}

func ambiguous(reason string, choices []opening) model.Mapping {
	ids := make([]int64, 0, len(choices))
	for _, c := range choices {
		ids = append(ids, c.entry.id)
	}
	slices.Sort(ids)
	return skip(model.Reason(fmt.Sprintf("%s: AniList %v", reason, ids)))
}

// The inverse must be unique in the same namespace and scope. An entry
// covering specials or a later season does not compete for a series opening.
func (s *Snapshot) reverse(c opening, source descriptor) model.Reason {
	links := s.edges[c.entry]
	for to := range links {
		if to.provider == source.provider && to.season == source.season && to != source {
			return "conflicting reverse mapping to another provider ID"
		}
	}
	pairs, ok := links[source]
	if !ok {
		return missingReverse
	}
	n, reason := pairs.episode(c.episode)
	if reason != "" {
		return reason
	}
	if n != 1 {
		return "opening episode pair is not reciprocal"
	}
	return ""
}

func (s *Snapshot) openings(source descriptor) []opening {
	var claims []opening
	for entry, pairs := range s.edges[source] {
		if entry.provider != aniList {
			continue
		}
		ep, reason := pairs.episode(1)
		if ep == 0 && reason == "" {
			continue
		}
		c := opening{entry, ep, reason}
		if reason == "" {
			c.reason = s.reverse(c, source)
		}
		claims = append(claims, c)
	}
	return claims
}

func (s *Snapshot) conflictingShow(from, expected descriptor) bool {
	for to, pairs := range s.edges[from] {
		if to.provider != expected.provider {
			continue
		}
		ep, reason := pairs.episode(1)
		if reason != "" || ep != 0 && (ep != 1 || to != expected) {
			return true
		}
	}
	return false
}

func (s *Snapshot) Series(tvdb model.TVDB, tmdb model.TMDB) model.Mapping {
	primary := descriptor{tvdbShow, int64(tvdb), 1}
	choices := s.openings(primary)
	if len(choices) == 0 {
		return skip("no AniList mapping for TVDB season 1 episode 1")
	}
	if len(choices) == 1 && choices[0].reason != "" {
		return skip(choices[0].reason)
	}
	secondary := descriptor{tmdbShow, int64(tmdb), 1}
	if tmdb > 0 && (s.conflictingShow(primary, secondary) || s.conflictingShow(secondary, primary)) {
		return skip("conflicting TVDB and TMDB show or opening episode")
	}
	evidence := s.openings(secondary)
	if len(evidence) == 0 {
		if len(choices) != 1 {
			return ambiguous("competing TVDB openings require independent TMDB evidence", choices)
		}
		c := choices[0]
		if c.episode != 1 {
			return skip("TVDB episode offset requires reciprocal TMDB evidence")
		}
		// Missing TMDB data is harmless for a plain 1:1 match. An existing
		// reverse edge to a different show or episode is not.
		if reason := s.reverse(c, secondary); tmdb > 0 && reason != "" && reason != missingReverse {
			return skip("conflicting TMDB reverse opening evidence")
		}
		return model.Mapping{ID: model.AniList(c.entry.id)}
	}

	// Intersect by episode as well as ID. An unsupported or one-way cut is
	// still a competitor, but cannot itself be selected.
	confirmed := make(map[descriptor]int64)
	for _, c := range evidence {
		if c.reason == "" {
			confirmed[c.entry] = c.episode
		}
	}
	var matches []opening
	for _, c := range choices {
		if c.reason == "" && confirmed[c.entry] == c.episode {
			matches = append(matches, c)
		}
	}
	switch len(matches) {
	case 0:
		return skip("TMDB and TVDB openings lack a consistent reciprocal AniList episode pair")
	case 1:
		return model.Mapping{ID: model.AniList(matches[0].entry.id)}
	default:
		return ambiguous("competing reciprocal TVDB and TMDB openings", matches)
	}
}

func (s *Snapshot) Movie(tmdb model.TMDB) model.Mapping {
	source := descriptor{tmdbMovie, int64(tmdb), 0}
	links := s.edges[source]
	if len(links) == 0 {
		return skip("no AniList mapping for TMDB movie")
	}
	if len(links) > 1 {
		return skip("multiple AniList mappings for TMDB movie")
	}
	choices := s.openings(source)
	if len(choices) == 0 {
		return skip("movie mapping does not cover the movie episode")
	}
	if choices[0].reason != "" {
		return skip(choices[0].reason)
	}
	return model.Mapping{ID: model.AniList(choices[0].entry.id)}
}

func (s *Snapshot) Season(tvdb model.TVDB, number int) model.Mapping {
	if number <= 0 {
		return skip("specials and unnumbered seasons are unsupported")
	}
	source := descriptor{tvdbShow, int64(tvdb), number}
	var entry descriptor
	for to := range s.edges[source] {
		if to.provider != aniList {
			continue
		}
		if entry.id != 0 {
			return skip("split season or competing AniList mappings")
		}
		entry = to
	}
	if entry.id == 0 {
		return skip("no AniList mapping for TVDB season")
	}
	last, reason := s.edges[source][entry].fullSeason()
	if reason != "" {
		return skip(reason)
	}
	if last != s.lastEpisode[source] {
		return skip("incomplete or unknown TVDB season coverage")
	}
	inverse := s.edges[entry]
	for to := range inverse {
		if to.provider == tvdbShow && to != source && (to.id != source.id || to.season != 0) {
			return skip("AniList entry spans multiple TVDB series or numbered seasons")
		}
	}
	reverseLast, reason := inverse[source].fullSeason()
	if reason != "" || reverseLast != last {
		return skip("missing or inconsistent reverse full-season mapping")
	}
	return model.Mapping{ID: model.AniList(entry.id)}
}
