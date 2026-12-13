package arr

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/calmcacil/reconciliarr/internal/mediapath"
	"github.com/calmcacil/reconciliarr/internal/model"
)

type movieFile struct {
	ID           *model.FileID   `json:"id"`
	MovieID      *model.RecordID `json:"movieId"`
	Path         string          `json:"path"`
	RelativePath string          `json:"relativePath"`
}

// Zero means Radarr explicitly reported no file. An omitted movieFile object
// alone says nothing about availability.
func (row resource) currentFileID() (model.FileID, error) {
	id := row.MovieFileID
	if f := row.MovieFile; f != nil {
		if f.MovieID != nil && *f.MovieID != row.ID {
			return 0, fmt.Errorf("embedded file belongs to movie %d", *f.MovieID)
		}
		if f.ID != nil {
			if id != nil && *id != *f.ID {
				return 0, errors.New("movieFileId disagrees with movieFile.id")
			}
			id = f.ID
		}
	}
	count := row.Statistics.FileCount
	if id == nil && row.HasFile == nil && count == nil {
		return 0, errors.New("missing movie file state")
	}
	present := id != nil && *id > 0
	if (id != nil && *id < 0) || (row.MovieFile != nil && !present) {
		return 0, errors.New("missing or invalid current movie file ID")
	}
	if row.HasFile != nil && *row.HasFile != present {
		return 0, errors.New("hasFile disagrees with current movie file ID")
	}
	if count != nil && (*count < 0 || (*count > 0) != present) {
		return 0, errors.New("movieFileCount disagrees with current movie file ID")
	}
	if !present {
		return 0, nil
	}
	return *id, nil
}

func (c *Client) resolveMovie(ctx context.Context, row resource, r *model.Record) error {
	r.Directory = *row.Path
	id, err := row.currentFileID()
	if err != nil {
		return err
	}
	if id == 0 {
		r.Skip = "unavailable: movie has no file"
		return nil
	}
	r.FileID = id
	f := row.MovieFile
	if f == nil || (f.Path == "" && f.RelativePath == "") {
		var detail movieFile
		if err := c.api.Get(ctx, fmt.Sprintf("/api/v3/moviefile/%d", id), nil, &detail); err != nil {
			return fmt.Errorf("read file %d: %w", id, err)
		}
		if detail.ID == nil || *detail.ID != id || (detail.MovieID != nil && *detail.MovieID != row.ID) {
			return fmt.Errorf("file %d: missing or inconsistent file identity", id)
		}
		f = &detail
	}
	if f.Path == "" && f.RelativePath == "" {
		return fmt.Errorf("file %d: missing both path and relativePath", id)
	}
	r.Path, r.Skip, err = f.resolvePath(*row.Path)
	if count := row.Statistics.FileCount; count != nil && *count > 1 {
		r.Skip = "multiple movie files"
	}
	return err
}

func (f movieFile) resolvePath(directory string) (string, model.Reason, error) {
	absolute, valid := mediapath.Clean(f.Path)
	if strings.HasSuffix(f.Path, "/") {
		absolute, valid = "", false
	}
	dir, ok := mediapath.Clean(directory)
	if !ok {
		return absolute, "invalid movie directory", nil
	}
	if absolute == dir {
		absolute, valid = "", false
	}
	var joined string
	if rel := f.RelativePath; rel != "" {
		if !mediapath.Valid(rel) || path.IsAbs(rel) || strings.HasSuffix(rel, "/") || strings.Contains(rel, ":/") {
			return absolute, "invalid relative movie file path", nil
		}
		joined = path.Join(dir, rel)
	}
	if f.Path == "" {
		return joined, "", nil
	}
	if !valid {
		return joined, "invalid absolute movie file path", nil
	}
	// Neither claim can safely be discarded from the collision index.
	if joined != "" && absolute != joined {
		return "", "", errors.New("movie file path disagrees with relativePath")
	}
	if !mediapath.Under(absolute, dir) {
		return absolute, "movie file outside movie directory", nil
	}
	return absolute, "", nil
}
