package model

import (
	"encoding/json"
	"strconv"
	"strings"
)

type Kind string

const (
	Series  Kind = "Series"
	Movie   Kind = "Movie"
	Season  Kind = "Season"
	Episode Kind = "Episode"
)

type RecordID int64
type FileID int64
type TVDB int64
type TMDB int64
type AniList int64
type ItemID string
type LibraryID string
type Revision string
type Reason string

type Record struct {
	Source    string
	Kind      Kind
	ID        RecordID
	TVDB      TVDB
	TMDB      TMDB
	FileID    FileID
	Directory string // Radarr directory is diagnostic and drift evidence, never a file claim
	Path      string // original Arr path, before rewriting
	Skip      Reason
}

func (r Record) Primary() (string, int64) {
	if r.Kind == Movie {
		return "Tmdb", int64(r.TMDB)
	}
	return "Tvdb", int64(r.TVDB)
}

type Library struct {
	ID           LibraryID
	Name         string
	Kinds        []Kind
	Roots        []string
	AniListFirst map[Kind]bool
}

type Item struct {
	ID           ItemID
	Kind         Kind
	Path         string
	SeriesID     ItemID
	Number       int // season index; zero for specials
	Providers    map[string]string
	Locked       bool
	LockedFields []string
	Revision     Revision
	Images       map[string]string
	Propagated   [32]byte // descendant metadata that UpdateItem may resave
	Versions     []string // movie media source paths
	Skip         Reason
	Raw          json.RawMessage // full detail for lossless metadata edits only
}

func (i Item) Provider(key string) string {
	for k, v := range i.Providers {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return ""
}

func Positive(value string) int64 {
	if value == "" || strings.Trim(value, "0123456789") != "" {
		return 0
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

type Match struct {
	Name      string
	Providers map[string]string
	Raw       json.RawMessage
}

type Image struct{ Type, URL string }

type Mapping struct {
	ID     AniList
	Reason Reason
}
