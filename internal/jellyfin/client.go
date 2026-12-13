// Package jellyfin translates Jellyfin's library and metadata APIs into reconciliation records.
package jellyfin

import (
	"context"
	"encoding/json"
	strict "encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/httpapi"
	"github.com/calmcacil/reconciliarr/internal/mediapath"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type Client struct {
	api *httpapi.Client
	// Resolved once per serial run. A server API key has no implicit user.
	detailUser string
}

func New(api *httpapi.Client) *Client { return &Client{api: api} }

var guid = regexp.MustCompile(`(?i)^(?:[0-9a-f]{32}|[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})$`)

func validID[T ~string](id T) bool {
	return guid.MatchString(string(id)) && strings.Trim(string(id), "0-") != ""
}

type typeOptions struct {
	Type              model.Kind
	ImageFetchers     []string
	ImageFetcherOrder []string
}

func (o typeOptions) aniListFirst() bool {
	for _, name := range o.ImageFetcherOrder {
		if slices.ContainsFunc(o.ImageFetchers, func(s string) bool { return strings.EqualFold(s, name) }) {
			return strings.EqualFold(name, "AniList")
		}
	}
	return false
}

func (c *Client) Libraries(ctx context.Context) ([]model.Library, error) {
	var folders []struct {
		ItemID                              model.LibraryID `json:"ItemId"`
		Name, CollectionType, RefreshStatus string
		Locations                           []string
		LibraryOptions                      struct{ TypeOptions []typeOptions }
	}
	if err := c.api.Get(ctx, "/Library/VirtualFolders", nil, &folders); err != nil {
		return nil, fmt.Errorf("Jellyfin virtual folders: %w", err)
	}
	if len(folders) == 0 {
		return nil, errors.New("no visible Jellyfin libraries")
	}
	libs := make([]model.Library, 0, len(folders))
	seen := make(map[model.LibraryID]bool)
	for _, folder := range folders {
		if !validID(folder.ItemID) || seen[folder.ItemID] || strings.TrimSpace(folder.Name) == "" {
			return nil, errors.New("invalid or duplicate Jellyfin library identity")
		}
		seen[folder.ItemID] = true
		lib := model.Library{ID: folder.ItemID, Name: folder.Name, AniListFirst: make(map[model.Kind]bool)}
		switch strings.ToLower(folder.CollectionType) {
		case "tvshows":
			lib.Kinds = []model.Kind{model.Series}
		case "movies":
			lib.Kinds = []model.Kind{model.Movie}
		case "mixed", "": // Mixed libraries may have a null collection type.
			lib.Kinds = []model.Kind{model.Series, model.Movie}
		default:
			// Keep incompatible libraries visible to exact-name selection.
			libs = append(libs, lib)
			continue
		}
		if folder.RefreshStatus != "" && !strings.EqualFold(folder.RefreshStatus, "Idle") {
			return nil, fmt.Errorf("Jellyfin library %q is not idle", lib.Name)
		}
		if len(folder.Locations) == 0 {
			return nil, fmt.Errorf("Jellyfin library %q has no visible roots", lib.Name)
		}
		for _, path := range folder.Locations {
			root, ok := mediapath.Clean(path)
			if !ok {
				return nil, fmt.Errorf("Jellyfin library %q has an invalid root", lib.Name)
			}
			lib.Roots = append(lib.Roots, root)
		}
		for _, options := range folder.LibraryOptions.TypeOptions {
			if _, exists := lib.AniListFirst[options.Type]; exists {
				return nil, fmt.Errorf("Jellyfin library %q has duplicate type options", lib.Name)
			}
			lib.AniListFirst[options.Type] = options.aniListFirst()
		}
		libs = append(libs, lib)
	}
	return libs, nil
}

func (c *Client) Item(ctx context.Context, id model.ItemID) (model.Item, error) {
	if !validID(id) {
		return model.Item{}, errors.New("invalid Jellyfin item ID")
	}
	if c.detailUser == "" {
		users, err := c.users(ctx)
		if err != nil {
			return model.Item{}, err
		}
		for _, user := range users {
			if user.Policy.IsAdministrator && user.Policy.EnableAllFolders && !user.Policy.IsDisabled {
				c.detailUser = user.ID
				break
			}
		}
		if c.detailUser == "" {
			return model.Item{}, errors.New("Jellyfin detail reads require an enabled administrator with all folders visible")
		}
	}
	var raw json.RawMessage
	q := url.Values{"UserId": {c.detailUser}}
	if err := c.api.Get(ctx, "/Items/"+string(id), q, &raw); err != nil {
		return model.Item{}, fmt.Errorf("Jellyfin item %s: %w", id, err)
	}
	var row itemDTO
	if strict.Unmarshal(raw, &row) != nil || row.ID != id {
		return model.Item{}, fmt.Errorf("invalid or mismatched Jellyfin item %s", id)
	}
	item, err := row.item()
	if err != nil {
		return model.Item{}, err
	}
	item.Raw = raw
	return item, nil
}

func (c *Client) SupportsAniList(ctx context.Context, id model.ItemID) (bool, error) {
	if !validID(id) {
		return false, errors.New("invalid Jellyfin item ID")
	}
	var info struct {
		ExternalIDInfos []struct{ Key string } `json:"ExternalIdInfos"`
	}
	if err := c.api.Get(ctx, "/Items/"+string(id)+"/MetadataEditor", nil, &info); err != nil {
		return false, fmt.Errorf("Jellyfin item %s metadata editor: %w", id, err)
	}
	if info.ExternalIDInfos == nil {
		return false, fmt.Errorf("Jellyfin item %s: missing external ID capabilities", id)
	}
	for _, field := range info.ExternalIDInfos {
		if strings.EqualFold(field.Key, "AniList") {
			return true, nil
		}
	}
	return false, nil
}
