package settings

import (
	"strings"

	"github.com/mediagrap/mediagrap/internal/renamepattern"
)

const DefaultMovieRenamePattern = "${title} (${year})/${title} (${year})"
const DefaultTVRenamePattern = "${showTitle}/Season ${seasonNumber}/${showTitle} - S${seasonNumberPad}E${episodeNumberPad} - ${episodeTitle}"

func validateRenamePattern(pattern string, tv bool) error {
	return renamepattern.Validate(pattern, renameTokens(tv))
}

func renameTokens(tv bool) map[string]struct{} {
	allowed := renamepattern.Allowed("originalTitle", "year", "resolution", "videoCodec", "audioCodec")
	if tv {
		for _, token := range []string{"showTitle", "showOriginalTitle", "seasonNumber", "seasonNumberPad", "episodeNumber", "episodeNumberPad", "episodeTitle"} {
			allowed[token] = struct{}{}
		}
	} else {
		allowed["title"] = struct{}{}
		allowed["edition"] = struct{}{}
		allowed["imdbId"] = struct{}{}
	}
	return allowed
}

// PreviewRenamePattern renders caller-supplied metadata or the Settings form's sample.
func PreviewRenamePattern(pattern string, tv bool, values map[string]string) (folder, filename string, err error) {
	if len(values) == 0 {
		if tv {
			values = map[string]string{
				"showTitle": "绝命毒师", "originalTitle": "Breaking Bad", "showOriginalTitle": "Breaking Bad",
				"seasonNumber": "1", "seasonNumberPad": "01", "episodeNumber": "1", "episodeNumberPad": "01",
				"episodeTitle": "化学老师", "year": "2008", "resolution": "1080p", "videoCodec": "H264", "audioCodec": "DTS-HD",
			}
		} else {
			values = map[string]string{
				"title": "盗梦空间", "originalTitle": "Inception", "year": "2010",
				"resolution": "4K", "videoCodec": "HEVC", "audioCodec": "TrueHD Atmos",
			}
		}
	}
	return renamepattern.RenderPath(strings.TrimSpace(pattern), values, renameTokens(tv))
}
