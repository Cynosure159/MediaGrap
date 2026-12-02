package metadata

import (
	"fmt"
	"strings"
)

// Movie locks use editable Record JSON names, not SQL columns or provider IDs.
// Keep the mapping explicit at the SQLite boundary; it also defines validation.
var movieLockFields = []struct{ name, column string }{
	{"title", "title"},
	{"originalTitle", "original_title"},
	{"year", "year"},
	{"overview", "overview"},
	{"runtimeMinutes", "runtime_minutes"},
	{"genres", "genres_json"},
	{"posterUrl", "poster_url"},
	{"backdropUrl", "backdrop_url"},
	{"rating", "rating"},
	{"votes", "votes"},
	{"contentRating", "content_rating"},
	{"directors", "directors_json"},
	{"writers", "writers_json"},
	{"studios", "studios_json"},
	{"cast", "cast_json"},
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
