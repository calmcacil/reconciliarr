package jellyfin

import (
	"context"
	"encoding/json"
	strict "encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/model"
)

type remoteResult struct {
	Name, SearchProviderName string
	ProviderIDs              map[string]string `json:"ProviderIds"`
}

func (r remoteResult) primary(provider, key string) int64 {
	if strings.EqualFold(r.SearchProviderName, provider) {
		for k, v := range r.ProviderIDs {
			if strings.EqualFold(k, key) {
				return model.Positive(v)
			}
		}
	}
	return 0
}

func (c *Client) Search(ctx context.Context, kind model.Kind, id int64) (model.Match, model.Reason, error) {
	var provider, key string
	switch kind {
	case model.Series:
		provider, key = "TheTVDB", "Tvdb"
	case model.Movie:
		provider, key = "TheMovieDb", "Tmdb"
	default:
		return model.Match{}, "", errors.New("invalid Jellyfin search kind")
	}
	if id <= 0 {
		return model.Match{}, "", errors.New("invalid Jellyfin search ID")
	}
	body := map[string]any{
		"SearchProviderName":       provider,
		"IncludeDisabledProviders": false,
		"SearchInfo":               map[string]any{"ProviderIds": map[string]string{key: strconv.FormatInt(id, 10)}},
	}
	var results []json.RawMessage
	if err := c.api.Post(ctx, "/Items/RemoteSearch/"+string(kind), nil, body, &results); err != nil {
		return model.Match{}, "", fmt.Errorf("Jellyfin %s search: %w", kind, err)
	}
	var match model.Match
	for _, raw := range results {
		var candidate remoteResult
		if strict.Unmarshal(raw, &candidate) != nil || !validProviders(candidate.ProviderIDs) {
			return model.Match{}, "", errors.New("malformed Jellyfin search result")
		}
		if candidate.primary(provider, key) != id {
			continue
		}
		if match.Raw != nil {
			return model.Match{}, "multiple exact Jellyfin search results", nil
		}
		match = model.Match{Name: candidate.Name, Providers: candidate.ProviderIDs, Raw: raw}
	}
	if match.Raw == nil {
		return model.Match{}, "no exact Jellyfin search result", nil
	}
	return match, "", nil
}

func (c *Client) Rematch(ctx context.Context, id model.ItemID, match model.Match) error {
	var candidate remoteResult
	if !validID(id) || strict.Unmarshal(match.Raw, &candidate) != nil || !validProviders(candidate.ProviderIDs) ||
		!maps.Equal(candidate.ProviderIDs, match.Providers) || candidate.Name != match.Name ||
		(candidate.primary("TheTVDB", "Tvdb") == 0 && candidate.primary("TheMovieDb", "Tmdb") == 0) {
		return errors.New("invalid Jellyfin rematch result")
	}
	q := url.Values{"replaceAllImages": {"true"}}
	return c.api.Post(ctx, "/Items/RemoteSearch/Apply/"+string(id), q, match.Raw, nil)
}

func validImage(image model.Image) bool {
	u, err := url.Parse(image.URL)
	return (image.Type == "Primary" || image.Type == "Banner") && err == nil &&
		(u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}

func (c *Client) Images(ctx context.Context, id model.ItemID) ([]model.Image, error) {
	if !validID(id) {
		return nil, errors.New("invalid Jellyfin item ID")
	}
	var result struct {
		TotalRecordCount *int
		Images           []struct {
			ProviderName, Type string
			URL                string `json:"Url"`
		}
	}
	q := url.Values{"providerName": {"AniList"}, "includeAllLanguages": {"true"}}
	if err := c.api.Get(ctx, "/Items/"+string(id)+"/RemoteImages", q, &result); err != nil {
		return nil, fmt.Errorf("Jellyfin item %s remote images: %w", id, err)
	}
	if result.Images == nil || result.TotalRecordCount == nil || *result.TotalRecordCount != len(result.Images) {
		return nil, errors.New("incomplete Jellyfin remote image list")
	}
	// Preserve Jellyfin's ranking and take at most one replacement per slot.
	var images []model.Image
	seen := make(map[string]bool)
	for _, row := range result.Images {
		image := model.Image{Type: row.Type, URL: row.URL}
		if strings.EqualFold(row.ProviderName, "AniList") && !seen[row.Type] && validImage(image) {
			images = append(images, image)
			seen[row.Type] = true
		}
	}
	return images, nil
}

func (c *Client) Download(ctx context.Context, id model.ItemID, image model.Image) error {
	if !validID(id) || !validImage(image) {
		return errors.New("invalid Jellyfin image request")
	}
	q := url.Values{"type": {image.Type}, "imageUrl": {image.URL}}
	return c.api.Post(ctx, "/Items/"+string(id)+"/RemoteImages/Download", q, nil, nil)
}
