package nfo

import "testing"

func TestEditTVTextOnlyReplacesSelectedText(t *testing.T) {
	edit := TVTextEdit{Kind: "show", Title: "One & Two", Plot: "<new>"}
	for _, tc := range []struct{ input, want string }{
		{`<tvshow><title lang="en"><![CDATA[One & Two]]></title><plot /></tvshow>`, `<tvshow><title lang="en"><![CDATA[One & Two]]></title><plot >&lt;new&gt;</plot></tvshow>`},
		{`<?xml version="1.0"?><tvshow><actor><title>Unchanged</title></actor></tvshow>`, `<?xml version="1.0"?><tvshow><actor><title>Unchanged</title></actor><title>One &amp; Two</title><plot>&lt;new&gt;</plot></tvshow>`},
		{`<tvshow><plot>Old</plot><title>Old</title></tvshow>`, `<tvshow><plot>&lt;new&gt;</plot><title>One &amp; Two</title></tvshow>`},
	} {
		if got, err := EditTVText([]byte(tc.input), edit); err != nil || string(got) != tc.want {
			t.Errorf("got %s, want %s, err %v", got, tc.want, err)
		}
	}
}

func TestEditTVTextRejectsUncertainEpisode(t *testing.T) {
	edit := TVTextEdit{Kind: "episode", Season: 1, Episode: 3, Title: "New"}
	const start = `<episodedetails><season>1</season><episode>3</episode>`
	const end = `</episodedetails>`
	for _, original := range []string{
		`<tvshow></tvshow>`, `<episodedetails><season>1</season><episode>4</episode></episodedetails>`, start + end + start + end, start + end + start, start + `<title>First</title><title>Second</title>` + end,
		start + `<plot><em>note</em></plot>` + end, start + end + `trailing garbage`, `<!DOCTYPE episodetails>` + start + end,
	} {
		if _, err := EditTVText([]byte(original), edit); err == nil {
			t.Errorf("accepted %s", original)
		}
	}
}
