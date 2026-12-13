package jellyfin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	strict "encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/mediapath"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type itemDTO struct {
	ID                                       model.ItemID `json:"Id"`
	Type                                     model.Kind
	Path                                     string
	SeriesID                                 model.ItemID `json:"SeriesId"`
	IndexNumber                              *int
	ProviderIDs                              map[string]string `json:"ProviderIds"`
	LockData                                 *bool
	LockedFields                             []string
	Etag                                     model.Revision
	ImageTags                                map[string]string
	BackdropImageTags, ScreenshotImageTags   []string
	MediaSourceCount                         *int
	MediaSources                             []struct{ Path string }
	SeriesName, OfficialRating, CustomRating string
	Tags                                     []string
}

func validProviders(ids map[string]string) bool {
	if ids == nil {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for key, value := range ids {
		fold := strings.ToUpper(key)
		if key == "" || strings.TrimSpace(key) != key || strings.TrimSpace(value) == "" || seen[fold] {
			return false
		}
		seen[fold] = true
	}
	return true
}

func (r itemDTO) item() (model.Item, error) {
	if !validID(r.ID) || r.Type == "" {
		return model.Item{}, errors.New("invalid Jellyfin item identity")
	}
	if r.LockData == nil || r.LockedFields == nil || r.ImageTags == nil || r.Etag == "" {
		return model.Item{}, fmt.Errorf("Jellyfin item %s: incomplete lock, image or revision data", r.ID)
	}
	if !validProviders(r.ProviderIDs) {
		return model.Item{}, fmt.Errorf("Jellyfin item %s: missing, invalid or duplicate provider IDs", r.ID)
	}
	item := model.Item{ID: r.ID, Kind: r.Type, Path: r.Path, SeriesID: r.SeriesID,
		Providers: r.ProviderIDs, Locked: *r.LockData, LockedFields: r.LockedFields,
		Revision: r.Etag, Images: r.ImageTags}
	for i, tag := range r.BackdropImageTags {
		item.Images["Backdrop:"+strconv.Itoa(i)] = tag
	}
	for i, tag := range r.ScreenshotImageTags {
		item.Images["Screenshot:"+strconv.Itoa(i)] = tag
	}
	if r.Type == model.Season || r.Type == model.Episode {
		fields, err := json.Marshal([]any{r.SeriesName, r.OfficialRating, r.CustomRating, r.Tags})
		if err != nil {
			return model.Item{}, err
		}
		item.Propagated = sha256.Sum256(fields)
		if !validID(r.SeriesID) {
			return model.Item{}, fmt.Errorf("Jellyfin item %s: missing series identity", r.ID)
		}
		if r.IndexNumber != nil {
			item.Number = *r.IndexNumber
		} else if r.Type == model.Season {
			item.Skip = "missing season number"
		}
	}
	if r.Type == model.Series || r.Type == model.Movie {
		if r.Path == "" {
			return model.Item{}, fmt.Errorf("Jellyfin item %s: missing path", r.ID)
		}
		path, ok := mediapath.Clean(r.Path)
		if !ok {
			item.Skip = "invalid Jellyfin path"
		}
		if r.Type == model.Movie {
			if r.MediaSources == nil || (r.MediaSourceCount != nil && *r.MediaSourceCount != len(r.MediaSources)) {
				return model.Item{}, fmt.Errorf("Jellyfin movie %s: incomplete media sources", r.ID)
			}
			for _, source := range r.MediaSources {
				if source.Path == "" {
					return model.Item{}, fmt.Errorf("Jellyfin movie %s: missing media source path", r.ID)
				}
				item.Versions = append(item.Versions, source.Path)
				if p, valid := mediapath.Clean(source.Path); !valid || p != path || strings.HasSuffix(r.Path, "/") || strings.HasSuffix(source.Path, "/") {
					item.Skip = "movie media source does not match item path"
				}
			}
			if len(item.Versions) == 0 {
				item.Skip = "no movie media source"
			} else if len(item.Versions) > 1 {
				item.Skip = "multiple movie versions"
			}
		}
	}
	return item, nil
}

func (c *Client) Inventory(ctx context.Context, lib model.Library) ([]model.Item, error) {
	if !validID(lib.ID) || len(lib.Kinds) == 0 {
		return nil, errors.New("invalid or incompatible Jellyfin library")
	}
	kinds := slices.Clone(lib.Kinds)
	if slices.Contains(kinds, model.Series) {
		kinds = append(kinds, model.Season)
	}
	return c.list(ctx, string(lib.ID), kinds, true)
}

func (c *Client) Descendants(ctx context.Context, parent model.Item) ([]model.Item, error) {
	// Jellyfin treats a non-folder ParentId as the user root. Never query it for a movie.
	id := parent.ID
	if parent.Kind == model.Movie {
		return nil, nil
	}
	if parent.Kind != model.Series || !validID(id) {
		return nil, fmt.Errorf("unsupported Jellyfin parent %s", id)
	}
	// A recursive Series query deliberately excludes virtual items. Walk the
	// season folders instead, so their locks and missing episodes are visible.
	seasons, err := c.list(ctx, string(id), []model.Kind{model.Season}, false)
	if err != nil {
		return nil, err
	}
	children := seasons
	for _, season := range seasons {
		if season.SeriesID != id {
			return nil, fmt.Errorf("Jellyfin season %s belongs to another series", season.ID)
		}
		episodes, err := c.list(ctx, string(season.ID), []model.Kind{model.Episode}, true)
		if err != nil {
			return nil, err
		}
		children = append(children, episodes...)
	}
	slices.SortFunc(children, func(a, b model.Item) int { return strings.Compare(string(a.ID), string(b.ID)) })
	for i, child := range children {
		if child.SeriesID != id || child.ID == id || (i > 0 && child.ID == children[i-1].ID) {
			return nil, fmt.Errorf("conflicting Jellyfin descendant %s under %s", child.ID, id)
		}
	}
	return children, nil
}

func (c *Client) list(ctx context.Context, parent string, kinds []model.Kind, recursive bool) ([]model.Item, error) {
	const limit = 200
	fields := "Path,ProviderIds,Settings,Etag,Tags,CustomRating"
	if slices.Contains(kinds, model.Movie) {
		fields += ",MediaSources,MediaSourceCount"
	}
	var names []string
	for _, k := range kinds {
		names = append(names, string(k))
	}
	q := url.Values{
		"ParentId": {parent}, "Recursive": {strconv.FormatBool(recursive)}, "CollapseBoxSetItems": {"false"},
		"Fields": {fields}, "IncludeItemTypes": {strings.Join(names, ",")},
		"EnableImages": {"true"}, "EnableUserData": {"false"}, "EnableTotalRecordCount": {"true"},
		"SortBy": {"SortName"}, "Limit": {strconv.Itoa(limit)},
	}
	var items []model.Item
	seen := make(map[model.ItemID]bool)
	total := -1
	for total < 0 || len(items) < total {
		start := len(items)
		q.Set("StartIndex", strconv.Itoa(start))
		var raw json.RawMessage
		if err := c.api.Get(ctx, "/Items", q, &raw); err != nil {
			return nil, fmt.Errorf("Jellyfin parent %s, offset %d: %w", parent, start, err)
		}
		var page struct {
			Items                        []itemDTO
			TotalRecordCount, StartIndex *int
		}
		if strict.Unmarshal(raw, &page) != nil || page.Items == nil || page.TotalRecordCount == nil ||
			page.StartIndex == nil || *page.StartIndex != start || *page.TotalRecordCount < 0 {
			return nil, fmt.Errorf("invalid Jellyfin page for %s at offset %d", parent, start)
		}
		if total >= 0 && total != *page.TotalRecordCount {
			return nil, fmt.Errorf("Jellyfin parent %s: total changed while paging", parent)
		}
		total = *page.TotalRecordCount
		if n := len(page.Items); n > limit || start+n > total || (n == 0 && start < total) {
			return nil, fmt.Errorf("inconsistent Jellyfin page size for %s at offset %d of %d", parent, start, total)
		}
		for _, row := range page.Items {
			item, err := row.item()
			if err != nil {
				return nil, err
			}
			if seen[item.ID] || string(item.ID) == parent {
				return nil, fmt.Errorf("repeated Jellyfin item %s under %s", item.ID, parent)
			}
			if !slices.Contains(kinds, item.Kind) {
				return nil, fmt.Errorf("unexpected Jellyfin item type for %s", item.ID)
			}
			seen[item.ID] = true
			items = append(items, item)
		}
	}
	return items, nil
}
