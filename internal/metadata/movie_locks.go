package metadata

import (
	"fmt"
	"slices"
	"strings"
)

// Movie locks use editable Record JSON names, not SQL columns or provider IDs.
// Keep the mapping explicit at the SQLite boundary; it also defines validation.
var movieLockFields = []struct {
	name, column string
	retain       func(*Record, Record)
}{
	{"title", "title", func(to *Record, from Record) { to.Title = from.Title }},
	{"originalTitle", "original_title", func(to *Record, from Record) { to.OriginalTitle = from.OriginalTitle }},
	{"year", "year", func(to *Record, from Record) { to.Year = from.Year }},
	{"overview", "overview", func(to *Record, from Record) { to.Overview = from.Overview }},
	{"runtimeMinutes", "runtime_minutes", func(to *Record, from Record) { to.RuntimeMinutes = from.RuntimeMinutes }},
	{"genres", "genres_json", func(to *Record, from Record) { to.Genres = from.Genres }},
	{"posterUrl", "poster_url", func(to *Record, from Record) { to.PosterURL = from.PosterURL }},
	{"backdropUrl", "backdrop_url", func(to *Record, from Record) { to.BackdropURL = from.BackdropURL }},
	{"rating", "rating", func(to *Record, from Record) { to.Rating = from.Rating }},
	{"votes", "votes", func(to *Record, from Record) { to.Votes = from.Votes }},
	{"contentRating", "content_rating", func(to *Record, from Record) { to.ContentRating = from.ContentRating }},
	{"directors", "directors_json", func(to *Record, from Record) { to.Directors = from.Directors }},
	{"writers", "writers_json", func(to *Record, from Record) { to.Writers = from.Writers }},
	{"studios", "studios_json", func(to *Record, from Record) { to.Studios = from.Studios }},
	{"cast", "cast_json", func(to *Record, from Record) { to.Cast = from.Cast }},
}

func retainMovieLocks(candidate *Record, saved Record) {
	candidate.LockedFields = saved.LockedFields
	for _, field := range movieLockFields {
		if slices.Contains(saved.LockedFields, field.name) {
			field.retain(candidate, saved)
		}
	}
}

func validatedMovieLocks(fields []string) ([]string, error) {
	if fields == nil {
		return nil, nil // Omitted/null is not an explicit unlock.
	}
	result := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, name := range fields {
		valid := false
		for _, field := range movieLockFields {
			if name == field.name {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("unknown movie locked field %q", name)
		}
		if !seen[name] {
			result = append(result, name)
			seen[name] = true
		}
	}
	return result, nil
}

type movieSaveMode int

const (
	movieSaveManual movieSaveMode = iota
	movieSaveHydration
	movieSaveProvider
)

func movieUpdateColumns(mode movieSaveMode, preserveLocks bool) string {
	columns := []string{"provider=excluded.provider", "provider_id=excluded.provider_id"}
	for _, field := range movieLockFields {
		value := "excluded." + field.column
		if mode == movieSaveProvider {
			// Evaluate locks inside the upsert, not from a pre-fetch snapshot.
			// CASE preserves SQL NULL, zero and empty JSON lists without fallback.
			value = "CASE WHEN EXISTS (SELECT 1 FROM json_each(media_metadata.locked_fields_json) WHERE value='" + field.name + "') THEN media_metadata." + field.column + " ELSE " + value + " END"
		}
		columns = append(columns, field.column+"="+value)
	}
	if !preserveLocks {
		columns = append(columns, "locked_fields_json=excluded.locked_fields_json")
	}
	columns = append(columns, "updated_at=datetime('now')")
	return strings.Join(columns, ",")
}
