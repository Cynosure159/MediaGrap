package metadata

import (
	"fmt"
	"strings"
)

// TV locks use the public TVRecord JSON names. Provider replacement and scoped
// synchronization evaluate these names inside the SQLite upsert so a concurrent
// manual save remains authoritative.
var tvLockFields = []struct{ name, column string }{
	{"title", "title"},
	{"originalTitle", "original_title"},
	{"year", "year"},
	{"overview", "overview"},
	{"genres", "genres_json"},
	{"posterUrl", "poster_url"},
	{"backdropUrl", "backdrop_url"},
	{"rating", "rating"},
	{"votes", "votes"},
	{"status", "status"},
	{"network", "network"},
	{"cast", "cast_json"},
	{"episodes", "episodes"},
}

func validatedTVLocks(fields []string) ([]string, error) {
	if fields == nil {
		return nil, nil // Omitted/null keeps the persisted lock set.
	}
	result := make([]string, 0, len(fields))
	seen := make(map[string]bool, len(fields))
	for _, name := range fields {
		valid := false
		for _, field := range tvLockFields {
			if name == field.name {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("unknown TV locked field %q", name)
		}
		if !seen[name] {
			result = append(result, name)
			seen[name] = true
		}
	}
	return result, nil
}

func tvFieldLocked(fields []string, name string) bool {
	for _, field := range fields {
		if field == name {
			return true
		}
	}
	return false
}

func tvUpdateColumns(mode tvSaveMode, preserveLocks bool) string {
	columns := []string{"provider=excluded.provider", "provider_id=excluded.provider_id", "tvdb_id=excluded.tvdb_id", "imdb_id=excluded.imdb_id"}
	for _, field := range tvLockFields {
		if field.name == "episodes" {
			continue
		}
		value := "excluded." + field.column
		if mode == tvSaveProvider {
			value = "CASE WHEN EXISTS (SELECT 1 FROM json_each(tv_metadata.locked_fields_json) WHERE value='" + field.name + "') THEN tv_metadata." + field.column + " ELSE " + value + " END"
		}
		columns = append(columns, field.column+"="+value)
	}
	if !preserveLocks {
		columns = append(columns, "locked_fields_json=excluded.locked_fields_json")
	}
	columns = append(columns, "updated_at=datetime('now')")
	return strings.Join(columns, ",")
}

type tvSaveMode int

const (
	tvSaveManual tvSaveMode = iota
	tvSaveHydration
	tvSaveProvider
)
