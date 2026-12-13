package jellyfin

import (
	"bytes"
	"context"
	"encoding/json"
	strict "encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/model"
)

type payload map[string]json.RawMessage

func Editable(item model.Item) model.Reason {
	_, why := editablePayload(item)
	return why
}

// UpdateItem takes a full DTO. Only Item (never list or MetadataEditor) supplies Raw.
func editablePayload(item model.Item) (payload, model.Reason) {
	if item.Skip != "" {
		return nil, item.Skip
	}
	if item.Kind != model.Movie && item.Kind != model.Series {
		return nil, "unsupported Jellyfin edit type"
	}
	var body payload
	var row itemDTO
	if strict.Unmarshal(item.Raw, &body) != nil || strict.Unmarshal(item.Raw, &row) != nil {
		return nil, "invalid Jellyfin detail payload"
	}
	seen := make(map[string]bool, len(body))
	for field := range body {
		key := strings.ToUpper(field)
		if seen[key] {
			return nil, "ambiguous Jellyfin detail fields"
		}
		seen[key] = true
		if key == "USERDATA" {
			delete(body, field)
		}
	}
	parsed, err := row.item()
	parsed.Raw = item.Raw
	if err != nil || !reflect.DeepEqual(parsed, item) {
		return nil, "incomplete or mismatched Jellyfin detail"
	}
	// Jellyfin suppresses null scalar values, including an unset DisplayOrder.
	// These arrays and required values distinguish a full detail from a sparse DTO.
	var metadata struct {
		Name, SortName, DateCreated                                   string
		People                                                        []struct{ Name, Type string }
		Tags, Genres, ProductionLocations, Taglines, AirDays          []string
		Studios                                                       []struct{ Name string }
		DisplayOrder, OriginalTitle, OriginalLanguage, OfficialRating *string
	}
	if strict.Unmarshal(item.Raw, &metadata) != nil || strings.TrimSpace(metadata.Name) == "" ||
		metadata.SortName == "" || metadata.DateCreated == "" || metadata.People == nil ||
		metadata.Tags == nil || metadata.Genres == nil || metadata.Studios == nil || metadata.Taglines == nil ||
		(item.Kind == model.Series && metadata.AirDays == nil) ||
		(item.Kind == model.Movie && metadata.ProductionLocations == nil) {
		return nil, "incomplete editable Jellyfin metadata"
	}
	// UpdateItem normalizes these fields even if the client didn't change them.
	if len(metadata.Taglines) > 1 {
		return nil, "multiple taglines cannot round-trip"
	}
	for _, person := range metadata.People {
		if strings.TrimSpace(person.Name) == "" || person.Type == "" {
			return nil, "incomplete Jellyfin cast metadata"
		}
	}
	for _, text := range []*string{metadata.OriginalTitle, metadata.OriginalLanguage, metadata.OfficialRating} {
		if text != nil && strings.TrimSpace(*text) == "" {
			return nil, "blank metadata cannot round-trip"
		}
	}
	studios := make([]string, len(metadata.Studios))
	for i, studio := range metadata.Studios {
		studios[i] = studio.Name
	}
	for _, entries := range [][]string{metadata.Tags, metadata.Genres, metadata.ProductionLocations, studios} {
		unique := make(map[string]bool, len(entries))
		for _, value := range entries {
			key := strings.ToUpper(value)
			if unique[key] || value == "" || value != strings.TrimSpace(value) {
				return nil, "metadata list cannot round-trip"
			}
			unique[key] = true
		}
	}
	return body, ""
}

func providersWithID(item model.Item, key, value string) (map[string]string, error) {
	if !strings.EqualFold(key, "AniList") && !(strings.EqualFold(key, "Tvdb") && item.Kind == model.Series) &&
		!(strings.EqualFold(key, "Tmdb") && item.Kind == model.Movie) {
		return nil, errors.New("unsupported Jellyfin provider edit")
	}
	if model.Positive(value) == 0 || item.Provider(key) != "" {
		return nil, errors.New("Jellyfin provider edit requires a missing key and positive ID")
	}
	ids := maps.Clone(item.Providers)
	ids[key] = value
	return ids, nil
}

func (c *Client) AddID(ctx context.Context, item model.Item, key, value string) error {
	body, why := editablePayload(item)
	if why != "" {
		return errors.New(string(why))
	}
	ids, err := providersWithID(item, key, value)
	if err != nil {
		return err
	}
	body["ProviderIds"], err = json.Marshal(ids)
	if err != nil {
		return err
	}
	return c.api.Post(ctx, "/Items/"+string(item.ID), nil, body, nil)
}

// VerifyEdit ignores save revisions and derived data such as external URLs. Use
// json.Number so int64 timestamps and ticks never compare through float64.
func VerifyEdit(before, after model.Item, key, value string) error {
	if before.ID != after.ID || before.Kind != after.Kind || before.Path != after.Path ||
		before.SeriesID != after.SeriesID || before.Number != after.Number || !slices.Equal(before.Versions, after.Versions) {
		return errors.New("Jellyfin identity or media path changed during edit")
	}
	if before.Locked != after.Locked || !slices.Equal(before.LockedFields, after.LockedFields) {
		return errors.New("Jellyfin locks changed during edit")
	}
	if !maps.Equal(before.Images, after.Images) {
		return errors.New("Jellyfin image tags changed during edit")
	}
	if why := Editable(before); why != "" {
		return errors.New(string(why))
	}
	if why := Editable(after); why != "" {
		return errors.New(string(why))
	}
	expected, err := providersWithID(before, key, value)
	if err != nil {
		return err
	}
	if len(expected) != len(after.Providers) {
		return errors.New("unexpected Jellyfin provider count after edit")
	}
	for name, want := range expected {
		observed := after.Provider(name)
		if name == key && model.Positive(observed) == model.Positive(want) {
			continue
		}
		if observed != want {
			return errors.New("unexpected Jellyfin provider value after edit")
		}
	}
	decode := func(raw json.RawMessage) (map[string]any, error) {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		var fields map[string]any
		err := d.Decode(&fields)
		return fields, err
	}
	old, err := decode(before.Raw)
	if err != nil {
		return errors.New("invalid Jellyfin metadata before edit")
	}
	now, err := decode(after.Raw)
	if err != nil {
		return errors.New("invalid Jellyfin metadata after edit")
	}
	for _, field := range []string{
		"Name", "SortName", "ForcedSortName", "OriginalTitle", "OriginalLanguage", "Overview", "People",
		"OfficialRating", "CustomRating", "CriticRating", "CommunityRating", "Tags", "Genres", "Taglines",
		"Studios", "ProductionLocations", "DateCreated", "EndDate", "PremiereDate", "ProductionYear",
		"IndexNumber", "ParentIndexNumber", "SeriesName", "DisplayOrder", "PreferredMetadataCountryCode",
		"PreferredMetadataLanguage", "AspectRatio", "RunTimeTicks", "Video3DFormat", "Status", "AirDays", "AirTime",
	} {
		if !reflect.DeepEqual(old[field], now[field]) {
			return fmt.Errorf("Jellyfin %s changed during provider edit", field)
		}
	}
	return nil
}
