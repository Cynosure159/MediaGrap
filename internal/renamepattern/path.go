package renamepattern

import (
	"errors"
	"regexp"
	"strings"
)

var unsafeFilenameChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

func SanitizeFilename(value string) string {
	value = unsafeFilenameChars.ReplaceAllString(value, " ")
	value = strings.Join(strings.Fields(value), " ")
	return strings.Trim(value, " .")
}

// RenderPath validates a rename template and sanitizes each rendered path segment.
func RenderPath(pattern string, values map[string]string, allowed map[string]struct{}) (folder, filename string, err error) {
	if err := Validate(pattern, allowed); err != nil {
		return "", "", err
	}
	stem, err := Render(pattern, values, allowed)
	if err != nil {
		return "", "", err
	}
	parts := strings.Split(stem, "/")
	for i, part := range parts {
		parts[i] = SanitizeFilename(part)
		if parts[i] == "" {
			if i == len(parts)-1 {
				return "", "", errors.New("naming pattern produced an empty filename")
			}
			return "", "", errors.New("naming pattern produced an invalid directory segment")
		}
	}
	return strings.Join(parts[:len(parts)-1], "/"), parts[len(parts)-1], nil
}
