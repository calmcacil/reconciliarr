package anibridge

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/calmcacil/reconciliarr/internal/model"
)

const (
	aniList   = "anilist"
	tvdbShow  = "tvdb_show"
	tmdbShow  = "tmdb_show"
	tmdbMovie = "tmdb_movie"
)

type descriptor struct {
	provider string
	id       int64
	season   int
}

type targets map[descriptor]ranges

// Snapshot retains each directed edge independently. SHA256 identifies the
// compressed artifact, so it can be compared directly with sha256sum.
type Snapshot struct {
	Schema, Generated, SHA256 string
	edges                     map[descriptor]targets
	lastEpisode               map[descriptor]int64
}

var (
	schemaV3        = regexp.MustCompile(`^3(\.[0-9]+){0,2}$`)
	otherDescriptor = regexp.MustCompile(`^\w+:\w+(:\w+)?$`)
)

func parseDescriptor(key string) (descriptor, error) {
	provider, rest, _ := strings.Cut(key, ":")
	id, scope, scoped := strings.Cut(rest, ":")
	d := descriptor{provider: provider, id: model.Positive(id)}
	switch provider {
	case tvdbShow, tmdbShow:
		n, ok := strings.CutPrefix(scope, "s")
		season, err := strconv.ParseUint(n, 10, 31)
		if !ok || err != nil || (len(n) > 1 && n[0] == '0') {
			return descriptor{}, errors.New("invalid show season scope")
		}
		d.season = int(season)
	case aniList, tmdbMovie:
		if scoped {
			return descriptor{}, errors.New("unexpected scope on AniList or movie descriptor")
		}
	default:
		if !otherDescriptor.MatchString(key) {
			return descriptor{}, errors.New("invalid mapping descriptor")
		}
		return descriptor{}, nil
	}
	if d.id == 0 || id[0] == '0' {
		return descriptor{}, fmt.Errorf("invalid %s ID", provider)
	}
	return d, nil
}

func decode(ctx context.Context, r io.Reader) (*Snapshot, error) {
	// jsontext checks duplicate names and UTF-8, including in ignored fields.
	d := jsontext.NewDecoder(r)
	t, err := d.ReadToken()
	if err != nil {
		return nil, err
	}
	if t.Kind() != '{' {
		return nil, errors.New("expected a mapping object")
	}
	s := &Snapshot{edges: make(map[descriptor]targets), lastEpisode: make(map[descriptor]int64)}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key, err := d.ReadToken()
		if err != nil {
			return nil, err
		}
		if key.Kind() == '}' {
			break
		}
		if err := s.readEntry(d, key.String()); err != nil {
			return nil, fmt.Errorf("entry near byte %d: %w", d.InputOffset(), err)
		}
	}
	// Read through the frame trailer, even if the JSON itself was complete.
	if _, err := d.ReadToken(); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("trailing JSON after mapping object")
	}
	if !schemaV3.MatchString(s.Schema) {
		return nil, errors.New("missing or unsupported schema_version (expected v3)")
	}
	if _, err := time.Parse(time.RFC3339, s.Generated); err != nil {
		return nil, errors.New("missing or invalid generated_on timestamp")
	}
	for from, links := range s.edges {
		for to := range links {
			if from.provider == aniList || to.provider == aniList {
				return s, nil
			}
		}
	}
	return nil, errors.New("no AniList mapping edges")
}

func (s *Snapshot) readEntry(d *jsontext.Decoder, key string) error {
	switch key {
	case "$meta":
		var meta struct {
			Schema    string `json:"schema_version"`
			Generated string `json:"generated_on"`
		}
		if err := json.UnmarshalDecode(d, &meta); err != nil {
			return err
		}
		s.Schema, s.Generated = meta.Schema, meta.Generated
		return nil
	case "$schema":
		var schema string
		return json.UnmarshalDecode(d, &schema)
	case "$includes":
		var includes []string
		if err := json.UnmarshalDecode(d, &includes); err != nil {
			return err
		}
		if len(includes) > 0 {
			return errors.New("snapshot must be self-contained")
		}
		return nil
	}
	from, err := parseDescriptor(key)
	if err != nil {
		return err
	}
	var links map[string]ranges
	if err := json.UnmarshalDecode(d, &links); err != nil {
		return err
	}
	if links == nil {
		return errors.New("expected target object")
	}
	for name, pairs := range links {
		to, err := parseDescriptor(name)
		if err != nil {
			return err
		}
		if pairs == nil {
			return errors.New("expected episode range object")
		}
		// Other providers can establish that a season continues past the
		// AniList edge. They cannot establish identity.
		for src, dst := range pairs {
			if from.provider == tvdbShow {
				s.observe(from, src)
			}
			if to.provider == tvdbShow {
				s.observe(to, dst)
			}
		}
		if from.provider == "" || to.provider == "" || from.provider == to.provider {
			continue
		}
		// Keep direct season-one TVDB/TMDB links as conflict evidence only.
		if from.provider != aniList && to.provider != aniList && (from.season != 1 || to.season != 1) {
			continue
		}
		if s.edges[from] == nil {
			s.edges[from] = make(targets)
		}
		s.edges[from][to] = pairs
	}
	return nil
}
