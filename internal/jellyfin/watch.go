package jellyfin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/model"
)

type userDTO struct {
	ID     string `json:"Id"`
	Policy struct{ IsAdministrator, EnableAllFolders, IsDisabled bool }
}

func (c *Client) users(ctx context.Context) ([]userDTO, error) {
	var users []userDTO
	if err := c.api.Get(ctx, "/Users", nil, &users); err != nil {
		return nil, fmt.Errorf("Jellyfin users: %w", err)
	}
	if len(users) == 0 {
		return nil, errors.New("no visible Jellyfin users")
	}
	slices.SortFunc(users, func(a, b userDTO) int { return strings.Compare(a.ID, b.ID) })
	for i, user := range users {
		if !validID(user.ID) || (i > 0 && user.ID == users[i-1].ID) {
			return nil, errors.New("invalid or duplicate Jellyfin user identity")
		}
	}
	return users, nil
}

// Exclude provider-derived keys and percentages based on the item's runtime.
type watchState struct {
	ItemID                           model.ItemID `json:"ItemId"`
	Played, IsFavorite, Likes        *bool
	PlaybackPositionTicks, PlayCount *int64
	LastPlayedDate                   string
	Rating                           *float64
}

// Watch fingerprints every (user, item) pair without retaining or logging user data.
func (c *Client) Watch(ctx context.Context, items []model.Item) (string, error) {
	if len(items) == 0 {
		return "", errors.New("empty Jellyfin watch scope")
	}
	ids := make([]string, len(items))
	for i, item := range items {
		if !validID(item.ID) {
			return "", errors.New("invalid Jellyfin watch scope")
		}
		ids[i] = string(item.ID)
	}
	slices.Sort(ids)
	if len(slices.Compact(ids)) != len(items) {
		return "", errors.New("duplicate item in Jellyfin watch scope")
	}
	users, err := c.users(ctx)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, user := range users {
		if err := enc.Encode(user.ID); err != nil {
			return "", err
		}
		for batch := range slices.Chunk(ids, 100) {
			q := url.Values{
				"UserId": {user.ID}, "Ids": {strings.Join(batch, ",")},
				"EnableUserData": {"true"}, "EnableImages": {"false"}, "EnableTotalRecordCount": {"true"},
			}
			var page struct {
				TotalRecordCount int
				Items            []struct {
					ID       model.ItemID `json:"Id"`
					UserData watchState
				}
			}
			if err := c.api.Get(ctx, "/Items", q, &page); err != nil {
				return "", fmt.Errorf("Jellyfin watch data: %w", err)
			}
			if len(page.Items) != len(batch) || page.TotalRecordCount != len(batch) {
				return "", errors.New("incomplete Jellyfin watch scope for a user")
			}
			states := make(map[string]watchState, len(batch))
			for _, row := range page.Items {
				s := row.UserData
				if s.ItemID != row.ID || s.Played == nil || s.IsFavorite == nil || s.PlayCount == nil ||
					s.PlaybackPositionTicks == nil || *s.PlayCount < 0 || *s.PlaybackPositionTicks < 0 {
					return "", errors.New("incomplete Jellyfin watch state")
				}
				states[string(row.ID)] = s
			}
			for _, id := range batch {
				state, ok := states[id]
				if !ok {
					return "", fmt.Errorf("missing Jellyfin watch state for %s", id)
				}
				if err := enc.Encode(state); err != nil {
					return "", err
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
