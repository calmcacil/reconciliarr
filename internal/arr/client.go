// Package arr reads Sonarr series and Radarr movies through their v3 APIs.
package arr

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/calmcacil/reconciliarr/internal/httpapi"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type Client struct {
	api  *httpapi.Client
	name string
	kind model.Kind
}

func New(api *httpapi.Client, name string, kind model.Kind) *Client {
	return &Client{api: api, name: name, kind: kind}
}

func (c *Client) endpoint() (string, error) {
	switch c.kind {
	case model.Series:
		return "/api/v3/series", nil
	case model.Movie:
		return "/api/v3/movie", nil
	default:
		return "", fmt.Errorf("%s: unsupported Arr kind %q", c.name, c.kind)
	}
}

type resource struct {
	ID          model.RecordID  `json:"id"`
	Path        *string         `json:"path"`
	TVDB        json.RawMessage `json:"tvdbId"`
	TMDB        json.RawMessage `json:"tmdbId"`
	HasFile     *bool           `json:"hasFile"`
	MovieFileID *model.FileID   `json:"movieFileId"`
	MovieFile   *movieFile      `json:"movieFile"`
	Statistics  struct {
		FileCount *int `json:"movieFileCount"`
	} `json:"statistics"`
}

// Keep the path claim even when the provider ID is missing or malformed.
func providerID(raw json.RawMessage) int64 {
	if len(raw) > 0 && raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return 0
		}
		return model.Positive(value)
	}
	return model.Positive(string(raw))
}

func (c *Client) Inventory(ctx context.Context) ([]model.Record, error) {
	endpoint, err := c.endpoint()
	if err != nil {
		return nil, err
	}
	var rows []resource
	if err := c.api.Get(ctx, endpoint, nil, &rows); err != nil {
		return nil, fmt.Errorf("%s inventory: %w", c.name, err)
	}
	seen := make(map[model.RecordID]bool, len(rows))
	records := make([]model.Record, 0, len(rows))
	for i, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if row.ID <= 0 || seen[row.ID] {
			return nil, fmt.Errorf("%s inventory: invalid or duplicate record ID %d at entry %d", c.name, row.ID, i+1)
		}
		seen[row.ID] = true
		result, err := c.resolve(ctx, row)
		if err != nil {
			return nil, err
		}
		records = append(records, result)
	}
	return records, nil
}

func (c *Client) Record(ctx context.Context, id model.RecordID) (model.Record, error) {
	endpoint, err := c.endpoint()
	if err != nil {
		return model.Record{}, err
	}
	if id <= 0 {
		return model.Record{}, fmt.Errorf("%s: invalid record ID %d", c.name, id)
	}
	var row resource
	if err := c.api.Get(ctx, fmt.Sprintf("%s/%d", endpoint, id), nil, &row); err != nil {
		return model.Record{}, fmt.Errorf("%s record %d: %w", c.name, id, err)
	}
	if row.ID != id {
		return model.Record{}, fmt.Errorf("%s record %d: received record ID %d", c.name, id, row.ID)
	}
	return c.resolve(ctx, row)
}

func (c *Client) resolve(ctx context.Context, row resource) (model.Record, error) {
	if row.Path == nil {
		return model.Record{}, fmt.Errorf("%s record %d: missing path", c.name, row.ID)
	}
	r := model.Record{Source: c.name, Kind: c.kind, ID: row.ID, TMDB: model.TMDB(providerID(row.TMDB))}
	if c.kind == model.Series {
		r.TVDB = model.TVDB(providerID(row.TVDB))
		r.Path = *row.Path
	} else if err := c.resolveMovie(ctx, row, &r); err != nil {
		return model.Record{}, fmt.Errorf("%s movie %d: %w", c.name, row.ID, err)
	}
	if field, id := r.Primary(); id == 0 && r.Skip == "" {
		r.Skip = model.Reason("missing or invalid source " + field + " ID")
	}
	return r, nil
}
