package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mediagrap/mediagrap/internal/renamepattern"
)

type renameVideo struct {
	id                  int64
	path, title         string
	season, first, last int
	missing             bool
}

type renameCatalog struct {
	title, original string
	year            sql.NullInt64
	videos          []renameVideo
}

func (s *Service) renameCatalog(ctx context.Context, p *RenamePlan) (renameCatalog, error) {
	var c renameCatalog
	b := &p.baseline
	if p.MediaItemID != nil {
		video := renameVideo{id: *p.MediaItemID}
		err := s.db.QueryRowContext(ctx, `SELECT m.source_id,s.root_path,m.relative_path,
			COALESCE(NULLIF(mm.title,''),m.title_hint),COALESCE(mm.original_title,''),COALESCE(mm.year,m.year_hint),
			COALESCE(e.show_id,0),COALESCE(sh.relative_path,'')
			FROM media_items m JOIN sources s ON s.id=m.source_id
			LEFT JOIN media_metadata mm ON mm.media_item_id=m.id
			LEFT JOIN tv_episodes e ON e.media_item_id=m.id LEFT JOIN tv_shows sh ON sh.id=e.show_id
			WHERE m.id=? AND m.missing=0 AND s.enabled=1`, *p.MediaItemID).
			Scan(&b.SourceID, &b.Root, &video.path, &c.title, &c.original, &c.year, &b.ShowID, &b.ShowPath)
		if err != nil {
			return c, err
		}
		if b.ShowID == 0 {
			c.videos = []renameVideo{video}
			return c, nil
		}
	} else if p.TVShowID != nil {
		b.ShowID = *p.TVShowID
		err := s.db.QueryRowContext(ctx, `SELECT sh.source_id,s.root_path,sh.relative_path,
			COALESCE(NULLIF(tm.title,''),sh.title_hint),COALESCE(tm.original_title,''),COALESCE(tm.year,sh.year_hint)
			FROM tv_shows sh JOIN sources s ON s.id=sh.source_id
			LEFT JOIN tv_metadata tm ON tm.show_id=sh.id WHERE sh.id=? AND s.enabled=1`, b.ShowID).
			Scan(&b.SourceID, &b.Root, &b.ShowPath, &c.title, &c.original, &c.year)
		if err != nil {
			return c, err
		}
	} else {
		return c, errors.New("rename target no longer exists")
	}

	// Include siblings when resolving ownership, even for a single episode.
	rows, err := s.db.QueryContext(ctx, `SELECT m.id,m.relative_path,m.missing,e.season_number,e.episode_start,e.episode_end,
		COALESCE(NULLIF(em.title,''),e.title_hint)
		FROM tv_episodes e JOIN media_items m ON m.id=e.media_item_id
		LEFT JOIN tv_episode_metadata em ON em.show_id=e.show_id AND em.season_number=e.season_number AND em.episode_number=e.episode_start
		WHERE e.show_id=? AND m.source_id=? ORDER BY e.season_number,e.episode_start,m.relative_path`, b.ShowID, b.SourceID)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var v renameVideo
		if err := rows.Scan(&v.id, &v.path, &v.missing, &v.season, &v.first, &v.last, &v.title); err != nil {
			return c, err
		}
		c.videos = append(c.videos, v)
	}
	return c, rows.Err()
}

func (p *RenamePlan) selected(v renameVideo) bool {
	return (p.MediaItemID == nil || *p.MediaItemID == v.id) &&
		(p.EpisodeID == nil || *p.EpisodeID == v.id) &&
		(p.SeasonNumber == nil || *p.SeasonNumber == v.season)
}

func (s *Service) buildRename(ctx context.Context, selection RenamePlan, allowDirectories bool) (RenamePlan, error) {
	p := RenamePlan{MediaItemID: selection.MediaItemID, TVShowID: selection.TVShowID, SeasonNumber: selection.SeasonNumber,
		EpisodeID: selection.EpisodeID, Pattern: strings.TrimSpace(selection.Pattern), Warnings: []string{}}
	c, err := s.renameCatalog(ctx, &p)
	if err != nil {
		return p, err
	}
	blocked := s.sourceWriteBlocked(ctx, p.baseline.SourceID)
	if blocked {
		c.videos = slices.DeleteFunc(c.videos, func(v renameVideo) bool { return v.missing })
	}
	root, err := s.OpenTVJobRoot(p.baseline.Root)
	if err != nil {
		if blocked {
			for _, v := range c.videos {
				if !p.selected(v) || v.missing {
					continue
				}
				video := renameItem("video", v.path, v.path)
				video.MediaItemID = v.id
				video.Operation, video.Conflict, video.Reason = "conflict", true, "source_unavailable"
				p.Items = append(p.Items, video)
			}
			if len(p.Items) > 0 {
				p.conflict(nil, "write_blocked")
				return p, nil
			}
		}
		return p, errors.New("rename source is unavailable or outside configured roots")
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil {
		return p, err
	}
	p.baseline.RootIdentity = renameIdentity(info)
	p.baseline.Files = make(map[string]renameStat)
	if blocked {
		p.conflict(nil, "write_blocked")
	} else if !isWritable(p.baseline.Root) {
		p.conflict(nil, "read_only")
	}

	dirs := make(map[string]map[string][]auditSidecar)
	claimed := make(map[string]bool)
	for _, v := range c.videos {
		if !p.selected(v) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return p, err
		}
		dir := filepath.Dir(v.path)
		if _, ok := dirs[dir]; !ok {
			parent, err := openTVJobDirectory(root, dir)
			if err != nil {
				return p, errors.New("media directory is unavailable or unsafe")
			}
			entries, err := fs.ReadDir(parent.FS(), ".")
			parent.Close()
			if err != nil {
				return p, errors.New("cannot read media directory")
			}
			dirs[dir] = auditSidecars(entries)
		}
		folder, stem, err := s.renameTarget(ctx, &p, c, v)
		if err != nil {
			return p, err
		}
		if folder == "" {
			folder = dir
		}
		video := renameItem("video", v.path, filepath.Join(folder, stem+filepath.Ext(v.path)))
		video.MediaItemID = v.id
		if v.missing {
			p.conflict(&video, "source_changed")
		}
		if isSampleVideo(video.PlannedPath) {
			p.conflict(&video, "scope_changed")
		}
		if p.baseline.ShowID != 0 {
			p.checkEpisode(v, &video)
		}
		p.Items = append(p.Items, video)
		for _, asset := range dirs[dir][fileStem(v.path)] {
			name := asset.name
			if asset.suffix != "" {
				name = stem + asset.suffix
			} else if p.baseline.ShowID != 0 || (allowDirectories && siblingMove(dir, folder)) {
				// Shared show/season files and assets carried by a directory
				// are not independent episode or basename operations.
				continue
			}
			item := renameItem(asset.kind, filepath.Join(dir, asset.name), filepath.Join(folder, name))
			if asset.ambiguous {
				if claimed[item.CurrentPath] {
					continue
				}
				claimed[item.CurrentPath] = true
				p.conflict(&item, "ambiguous_owner")
			}
			p.Items = append(p.Items, item)
		}
	}
	if len(p.Items) == 0 {
		return p, errors.New("no videos matched the selected scope")
	}
	if p.baseline.ShowID != 0 {
		if err := s.checkShowScope(ctx, &p, c); err != nil {
			return p, err
		}
	}
	if allowDirectories {
		if err := s.addRenameDirectories(ctx, root, &p); err != nil {
			return p, err
		}
	}
	if err := s.checkRenameOwnership(ctx, root, &p); err != nil {
		return p, err
	}
	if err := s.checkExtraReclassification(ctx, root, &p); err != nil {
		return p, err
	}
	if err := s.checkRenamePaths(ctx, root, &p); err != nil {
		return p, err
	}
	return p, nil
}

func renameItem(kind, current, target string) RenamePlanItem {
	op := "rename"
	if current == target {
		op = "keep"
	}
	return RenamePlanItem{Kind: kind, CurrentPath: current, PlannedPath: target, Operation: op, Status: "pending"}
}

func renderNamingTemplate(pattern string, tokens map[string]string) (string, string, error) {
	allowed := make(map[string]struct{}, len(tokens))
	for token := range tokens {
		allowed[token] = struct{}{}
	}
	return renamepattern.RenderPath(pattern, tokens, allowed)
}

func (s *Service) renameTarget(ctx context.Context, p *RenamePlan, c renameCatalog, v renameVideo) (string, string, error) {
	tokens := map[string]string{"year": "", "resolution": "", "videoCodec": "", "audioCodec": "", "originalTitle": c.original}
	if c.year.Valid {
		tokens["year"] = strconv.FormatInt(c.year.Int64, 10)
	}
	if strings.Contains(p.Pattern, "resolution") || strings.Contains(p.Pattern, "videoCodec") || strings.Contains(p.Pattern, "audioCodec") {
		inspection, err := s.InspectMedia(ctx, v.id)
		if err != nil {
			return "", "", err
		}
		if len(inspection.Video) > 0 {
			video := inspection.Video[0]
			tokens["resolution"] = resolutionLabel(video.Width, video.Height)
			tokens["videoCodec"] = strings.ToUpper(video.Codec)
		}
		if len(inspection.Audio) > 0 {
			tokens["audioCodec"] = strings.ToUpper(inspection.Audio[0].Codec)
		}
	}
	if p.TVShowID == nil {
		tokens["title"], tokens["edition"], tokens["imdbId"] = c.title, "", ""
	} else {
		tokens["showTitle"], tokens["showOriginalTitle"], tokens["episodeTitle"] = c.title, c.original, v.title
		tokens["seasonNumber"], tokens["seasonNumberPad"] = strconv.Itoa(v.season), fmt.Sprintf("%02d", v.season)
		tokens["episodeNumber"], tokens["episodeNumberPad"] = strconv.Itoa(v.first), fmt.Sprintf("%02d", v.first)
		if v.last > v.first {
			// The scanner accepts both S01E01E02 and 1x01-02.
			_, single, err := renderNamingTemplate(p.Pattern, tokens)
			if err != nil {
				return "", "", err
			}
			separator := "E"
			if episodeXPattern.MatchString(single) {
				separator = "-"
			}
			tokens["episodeNumber"] += separator + strconv.Itoa(v.last)
			tokens["episodeNumberPad"] += separator + fmt.Sprintf("%02d", v.last)
		}
	}
	return renderNamingTemplate(p.Pattern, tokens)
}

func (p *RenamePlan) checkEpisode(v renameVideo, item *RenamePlanItem) {
	season, first, last, ok := parseEpisodeHint(filepath.Base(item.PlannedPath))
	if !ok || season != v.season || first != v.first || last != v.last {
		p.conflict(item, "episode_range")
	}
	show, title, _ := tvShowHint(item.PlannedPath)
	if title == "" || (p.baseline.TargetShow != "" && p.baseline.TargetShow != show) {
		p.conflict(item, "scope_changed")
	}
	p.baseline.TargetShow = show
	folder := filepath.Base(filepath.Dir(item.PlannedPath))
	if match := seasonDirectoryPattern.FindStringSubmatch(folder); match != nil {
		n, _ := strconv.Atoi(match[1])
		if n != v.season && filepath.Dir(item.CurrentPath) != filepath.Dir(item.PlannedPath) {
			p.conflict(item, "scope_changed")
		}
	}
}

func episodeSeriesName(path string) string {
	stem := fileStem(path)
	match := episodePattern.FindStringIndex(stem)
	if match == nil {
		match = episodeXPattern.FindStringIndex(stem)
	}
	if match == nil {
		return ""
	}
	// Keep every part of a dotted release title, including the year.
	prefix := strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(stem[:match[0]])
	return strings.Join(strings.Fields(prefix), " ")
}

func (s *Service) checkShowScope(ctx context.Context, p *RenamePlan, c renameCatalog) error {
	b := p.baseline
	moving := b.ShowPath != b.TargetShow
	if moving {
		// A slice cannot reassign the show. A flat source can still be
		// organized into its own named folder if all episodes move together.
		scoped := p.SeasonNumber != nil || p.EpisodeID != nil
		flatFolder := b.ShowPath == "." && strings.EqualFold(filepath.Base(b.TargetShow), renamepattern.SanitizeFilename(c.title))
		if p.MediaItemID != nil || (scoped && !flatFolder) {
			p.conflict(nil, "scope_changed")
		}
		var occupied bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tv_shows WHERE source_id=? AND relative_path=? AND id<>?)`,
			b.SourceID, b.TargetShow, b.ShowID).Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			p.conflict(nil, "target_conflict")
		}
	}
	// In a flat source, the classifier shares a directory key between
	// unrelated filename prefixes. Do not silently rename them as one show.
	names := make(map[string]string)
	originalNames := make(map[string]string)
	seasons := make(map[string]int)
	targets := make(map[int64]string)
	for _, item := range p.Items {
		if item.Kind == "video" {
			targets[item.MediaItemID] = item.PlannedPath
		}
	}
	for _, v := range c.videos {
		path, selected := targets[v.id]
		if !selected {
			path = v.path
			if moving {
				p.conflict(nil, "scope_changed")
			}
		}
		if v.missing {
			continue
		}
		dir := filepath.Dir(path)
		name := episodeSeriesName(filepath.Base(path))
		originalDir := filepath.Dir(v.path)
		originalName := episodeSeriesName(filepath.Base(v.path))
		if originalName != "" {
			if previous := originalNames[originalDir]; previous != "" && !strings.EqualFold(previous, originalName) {
				p.conflict(nil, "ambiguous_owner")
			}
			originalNames[originalDir] = originalName
		}
		if name != "" {
			if prev := names[dir]; prev != "" && !strings.EqualFold(prev, name) {
				p.conflict(nil, "ambiguous_owner")
			}
			names[dir] = name
		}
		dst := filepath.Dir(path)
		if other, ok := seasons[dst]; ok && other != v.season {
			p.conflict(nil, "ambiguous_owner")
		}
		seasons[dst] = v.season
	}
	return nil
}
