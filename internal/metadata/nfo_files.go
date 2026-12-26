package metadata

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/mediagrap/mediagrap/internal/files"
)

// SetNFODirectory binds browser and import operations to the library's startup roots.
func (s *Service) SetNFODirectory(open func(string) (*os.Root, error)) {
	s.openNFODir = open
}

func (s *Service) openNFOParent(path string) (*os.Root, error) {
	parent := filepath.Dir(path)
	dir, err := s.openNFODir(parent)
	if err != nil {
		return nil, err
	}
	// The configured alias must still name the directory opened from the startup anchor.
	if dir.Name() != parent {
		pinned, openErr := dir.Stat(".")
		current, statErr := os.Stat(parent)
		if openErr != nil || statErr != nil || !os.SameFile(pinned, current) {
			dir.Close()
			return nil, files.ErrOutsideMediaRoot
		}
	}
	return dir, nil
}

func (s *Service) ReadMovieNFO(mediaPath string) (string, []byte, bool, error) {
	dir, err := s.openNFOParent(mediaPath)
	if err != nil {
		return "", nil, false, err
	}
	defer dir.Close()
	target, err := movieNFOTarget(dir, mediaPath)
	if err != nil {
		return "", nil, false, err
	}
	data, exists, err := readNFO(dir, target)
	return target, data, exists, err
}

func (s *Service) ReadTVNFO(path string) ([]byte, bool, error) {
	dir, err := s.openNFOParent(path)
	if err != nil {
		return nil, false, err
	}
	defer dir.Close()
	return readNFO(dir, path)
}

func readNFO(dir *os.Root, path string) ([]byte, bool, error) {
	info, err := dir.Lstat(filepath.Base(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("inspect existing NFO: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, false, errors.New("existing NFO must be a regular file")
	}
	if info.Size() > tvNFOLimit {
		return nil, false, errors.New("existing NFO exceeds the 1 MiB safety limit")
	}
	file, err := dir.Open(filepath.Base(path))
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	contents, err := io.ReadAll(io.LimitReader(file, tvNFOLimit+1))
	if len(contents) > tvNFOLimit {
		return nil, false, errors.New("existing NFO exceeds the 1 MiB safety limit")
	}
	if err != nil {
		return nil, false, fmt.Errorf("read existing NFO: %w", err)
	}
	return contents, true, nil
}

func writeNFO(dir *os.Root, target string, content []byte) error {
	name := filepath.Base(target)
	temporary := ".mediagrap-" + uuid.NewString() + ".tmp"
	f, err := dir.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(temporary)
	if err := files.StageFile(f, content, name, dir.Lstat); err != nil {
		return err
	}
	return dir.Rename(temporary, name)
}

func movieNFOTarget(dir *os.Root, mediaPath string) (string, error) {
	named := strings.TrimSuffix(mediaPath, filepath.Ext(mediaPath)) + ".nfo"
	for _, target := range []string{named, filepath.Join(filepath.Dir(mediaPath), "movie.nfo")} {
		if _, err := dir.Lstat(filepath.Base(target)); err == nil {
			return target, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("inspect NFO target: %w", err)
		}
	}
	return named, nil
}

// MovieWriteTarget applies the browser's ownership rules to automation previews and execution.
func (s *Service) MovieWriteTarget(ctx context.Context, id int64, mediaPath string) (string, error) {
	dir, err := s.openNFOParent(mediaPath)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	return s.movieWriteTarget(ctx, dir, id, mediaPath)
}

var ErrSharedMovieNFO = fmt.Errorf("%w: multiple movies share this NFO target. Use separate sidecars or directories", ErrNFOConflict)

func (s *Service) movieWriteTarget(ctx context.Context, dir *os.Root, id int64, mediaPath string) (string, error) {
	target, err := movieNFOTarget(dir, mediaPath)
	if err != nil {
		return "", err
	}
	siblings, err := s.movieSiblings(ctx, id, target)
	if err != nil {
		return "", err
	}
	name := filepath.Base(target)
	fallback, err := sameMovieSidecar(dir, name, "movie.nfo", mediaPath)
	if err != nil {
		return "", err
	}
	for _, other := range siblings {
		named := strings.TrimSuffix(other, filepath.Ext(other)) + ".nfo"
		same, err := sameMovieSidecar(dir, name, named, mediaPath)
		if err != nil {
			return "", err
		}
		if same {
			return "", ErrSharedMovieNFO
		}
		// A directory-wide movie.nfo is shared only by films without a named sidecar.
		if fallback {
			if _, err := dir.Lstat(named); errors.Is(err, os.ErrNotExist) {
				return "", ErrSharedMovieNFO
			} else if err != nil {
				return "", err
			}
		}
	}
	return target, nil
}

// The media volume determines case sensitivity. For a new NFO, look up the
// existing video under the other spelling without creating probe files.
func sameMovieSidecar(dir *os.Root, target, other, video string) (bool, error) {
	if target == other {
		return true, nil
	}
	if !strings.EqualFold(target, other) {
		return false, nil
	}
	info, err := dir.Lstat(target)
	if errors.Is(err, os.ErrNotExist) {
		info, err = dir.Lstat(filepath.Base(video))
		other = strings.TrimSuffix(other, ".nfo") + filepath.Ext(video)
	}
	if err != nil {
		return false, err
	}
	alias, err := dir.Lstat(other)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return os.SameFile(info, alias), nil
}

// Include overlapping sources. Close the rows before looking up sibling files on disk.
func (s *Service) movieSiblings(ctx context.Context, id int64, target string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,root_path FROM sources WHERE enabled=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var siblings []string
	folders := map[int64]string{}
	for rows.Next() {
		var sourceID int64
		var root string
		if err := rows.Scan(&sourceID, &root); err != nil {
			return nil, err
		}
		if rel, err := filepath.Rel(root, filepath.Dir(target)); err == nil && filepath.IsLocal(rel) {
			folders[sourceID] = rel
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for sourceID, folder := range folders {
		prefix := ""
		if folder != "." {
			prefix = folder + string(filepath.Separator)
		}
		matches, err := s.db.QueryContext(ctx, `SELECT m.relative_path FROM media_items m
            WHERE m.source_id=? AND m.id<>? AND m.missing=0
              AND m.relative_path>=? AND m.relative_path<? AND instr(substr(m.relative_path,length(?)+1),?)=0
              AND NOT EXISTS (SELECT 1 FROM tv_episodes e WHERE e.media_item_id=m.id)`, sourceID, id, prefix, prefix+string(unicode.MaxRune), prefix, string(filepath.Separator))
		if err != nil {
			return nil, err
		}
		for matches.Next() {
			var path string
			if err := matches.Scan(&path); err != nil {
				matches.Close()
				return nil, err
			}
			siblings = append(siblings, filepath.Base(path))
		}
		matches.Close()
		if err := matches.Err(); err != nil {
			return nil, err
		}
	}
	return siblings, nil
}
