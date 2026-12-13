package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/calmcacil/reconciliarr/internal/mediapath"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type Server struct {
	URL string `yaml:"url"`
	Key string `yaml:"api_key"`
}

type Rewrite struct{ From, To string }

type Source struct {
	Server  `yaml:",inline"`
	Name    string
	Rewrite *Rewrite
	Kind    model.Kind `yaml:"-"`
}

type AniList struct {
	Libraries   []string
	MappingPath string `yaml:"mapping_path"`
	Artwork     string
}

type Config struct {
	Jellyfin Server
	Sources  []Source
	AniList  *AniList
}

func Load(filename string) (Config, error) {
	var raw struct {
		Jellyfin       Server
		Sonarr, Radarr []Source
		AniList        *AniList
	}
	data, err := os.ReadFile(filename)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	var tree yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if dec.Decode(&tree) != nil || dec.Decode(new(yaml.Node)) != io.EOF {
		return Config{}, errors.New("expected one valid YAML document")
	}
	if err := validateNodes(&tree); err != nil {
		return Config{}, err
	}
	dec = yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	// YAML decoder diagnostics may quote API keys or whole source lines.
	if dec.Decode(&raw) != nil {
		return Config{}, errors.New("unknown or duplicate setting, or incorrect YAML structure")
	}
	if err := raw.Jellyfin.validate(); err != nil {
		return Config{}, fmt.Errorf("jellyfin: %w", err)
	}
	c := Config{Jellyfin: raw.Jellyfin, AniList: raw.AniList}
	names := map[string]bool{}
	for _, src := range append(raw.Sonarr, raw.Radarr...) {
		if !validName(src.Name) || names[src.Name] {
			return Config{}, errors.New("source names must be nonempty and unique")
		}
		names[src.Name] = true
		if err := src.validate(); err != nil {
			return Config{}, fmt.Errorf("source %q: %w", src.Name, err)
		}
		src.Kind = model.Series
		if len(c.Sources) >= len(raw.Sonarr) {
			src.Kind = model.Movie
		}
		if r := src.Rewrite; r != nil {
			var from, to bool
			r.From, from = mediapath.Clean(r.From)
			r.To, to = mediapath.Clean(r.To)
			if !from || !to {
				return Config{}, fmt.Errorf("source %q: expected absolute rewrite prefixes without traversal", src.Name)
			}
		}
		c.Sources = append(c.Sources, src)
	}
	if len(c.Sources) == 0 {
		return Config{}, errors.New("at least one Sonarr or Radarr source required")
	}
	if a := c.AniList; a != nil {
		if len(a.Libraries) == 0 {
			return Config{}, errors.New("anilist.libraries must not be empty")
		}
		for _, lib := range a.Libraries {
			if !validName(lib) {
				return Config{}, errors.New("invalid anilist library name")
			}
		}
		if a.Artwork == "" {
			a.Artwork = "off"
		}
		if a.Artwork != "off" && a.Artwork != "prefer-anilist" {
			return Config{}, errors.New("anilist.artwork must be off or prefer-anilist")
		}
		if a.MappingPath != "" && !filepath.IsAbs(a.MappingPath) {
			a.MappingPath = filepath.Join(filepath.Dir(filename), a.MappingPath)
		}
	}
	return c, nil
}

func validateNodes(n *yaml.Node) error {
	if n.Kind == yaml.AliasNode || n.Kind == yaml.ScalarNode && (n.ShortTag() != "!!str" || strings.TrimSpace(n.Value) == "") {
		return fmt.Errorf("expected a nonempty string at line %d (no aliases)", n.Line)
	}
	for _, child := range n.Content {
		if err := validateNodes(child); err != nil {
			return err
		}
	}
	return nil
}

func validName(s string) bool {
	return s != "" && strings.TrimSpace(s) == s && strings.IndexFunc(s, unicode.IsControl) < 0
}

var reference = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)

func (s *Server) validate() error {
	u, err := url.Parse(s.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(s.URL, "?#\\ \t\r\n") || strings.HasSuffix(u.Host, ":") || (u.Path != "" && !mediapath.Valid(u.Path)) {
		return errors.New("expected an absolute HTTP(S) base URL without credentials, query or fragment")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return errors.New("invalid server port")
		}
	}
	if m := reference.FindStringSubmatch(s.Key); m != nil {
		s.Key = os.Getenv(m[1])
		if strings.TrimSpace(s.Key) == "" {
			return fmt.Errorf("environment variable %s is missing or empty", m[1])
		}
	} else if strings.Contains(s.Key, "${") {
		return errors.New("expected a whole-value ${NAME} reference")
	}
	if !validName(s.Key) || strings.ContainsAny(s.Key, `"\`) {
		return errors.New("missing or invalid API key")
	}
	return nil
}
