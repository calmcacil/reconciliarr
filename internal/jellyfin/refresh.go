package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/calmcacil/reconciliarr/internal/httpapi"
	"github.com/calmcacil/reconciliarr/internal/model"
)

// ErrRefreshUncertain reports a refresh submission whose outcome is unknown:
// the request may have reached Jellyfin even though no 204 response arrived.
var ErrRefreshUncertain = httpapi.ErrUncertain

// RefreshShow queues one full metadata and image refresh for a show without
// replacing metadata. It never retries.
func (c *Client) RefreshShow(ctx context.Context, id model.ItemID) error {
	if !validID(id) {
		return errors.New("invalid Jellyfin item ID")
	}
	q := url.Values{
		"metadataRefreshMode": {"FullRefresh"},
		"imageRefreshMode":    {"FullRefresh"},
		"replaceAllMetadata":  {"false"},
		"replaceAllImages":    {"true"},
	}
	if err := c.api.PostNoContent(ctx, "/Items/"+string(id)+"/Refresh", q); err != nil {
		return fmt.Errorf("Jellyfin refresh %s: %w", id, err)
	}
	return nil
}
