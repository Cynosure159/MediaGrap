package nfo

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// TVTextEdit changes only the two direct text children of one Kodi entry.
type TVTextEdit struct {
	Kind            string
	Season, Episode int
	Title, Plot     string
}

// EditTVText keeps the original bytes outside the edited fields, including
// other episodedetails entries in a multi-episode file.
func EditTVText(input []byte, edit TVTextEdit) ([]byte, error) {
	root := map[string]string{"show": "tvshow", "season": "season", "episode": "episodedetails"}[edit.Kind]
	d := xml.NewDecoder(bytes.NewReader(input))
	var start, end int64
	for {
		pos := d.InputOffset()
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch token := token.(type) {
		case xml.CharData:
			if len(bytes.TrimSpace(token)) != 0 {
				return nil, errors.New("unexpected text outside TV NFO entry")
			}
		case xml.Directive:
			return nil, errors.New("unsupported TV NFO directive")
		case xml.StartElement:
			if token.Name != (xml.Name{Local: root}) {
				return nil, fmt.Errorf("expected a %s NFO entry", root)
			}
			var id struct {
				Seasons  []int `xml:"season"`
				Episodes []int `xml:"episode"`
			}
			if err := d.DecodeElement(&id, &token); err != nil {
				return nil, err
			}
			if edit.Kind != "show" && (len(id.Seasons) != 1 || id.Seasons[0] != edit.Season) {
				return nil, errors.New("cannot verify TV NFO season")
			}
			if edit.Kind == "episode" {
				if len(id.Episodes) != 1 {
					return nil, errors.New("cannot verify TV NFO episode")
				}
				if id.Episodes[0] != edit.Episode {
					continue
				}
			}
			if end != 0 {
				return nil, errors.New("multiple matching TV NFO entries")
			}
			start, end = pos, d.InputOffset()
		}
	}
	if end == 0 {
		return nil, errors.New("no matching TV NFO entry")
	}
	var out bytes.Buffer
	out.Write(input[:start])
	if err := editTVEntry(&out, input[start:end], edit); err != nil {
		return nil, err
	}
	out.Write(input[end:])
	return out.Bytes(), nil
}

func editTVEntry(out *bytes.Buffer, entry []byte, edit TVTextEdit) error {
	d := xml.NewDecoder(bytes.NewReader(entry))
	if _, err := d.Token(); err != nil { // root start
		return err
	}
	fields := map[string]string{"title": edit.Title, "plot": edit.Plot}
	var copied int64
	for {
		pos := d.InputOffset()
		token, err := d.Token()
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case xml.StartElement:
			name := token.Name.Local
			if token.Name.Space != "" || (name != "title" && name != "plot") {
				if err := d.Skip(); err != nil {
					return err
				}
				continue
			}
			value, ok := fields[name]
			if !ok {
				return fmt.Errorf("multiple %s fields in TV NFO entry", name)
			}
			delete(fields, name)
			start := d.InputOffset()
			text, end, err := readTVText(d, name)
			if err != nil {
				return err
			}
			if text == value {
				continue
			}
			if d.InputOffset() == start { // <plot/> has a synthetic end token.
				out.Write(entry[copied : start-2])
				out.WriteByte('>')
				xml.EscapeText(out, []byte(value))
				out.WriteString("</" + name + ">")
			} else {
				out.Write(entry[copied:start])
				xml.EscapeText(out, []byte(value))
			}
			copied = end
		case xml.EndElement:
			if pos == d.InputOffset() {
				return errors.New("cannot edit an empty TV NFO element")
			}
			out.Write(entry[copied:pos])
			for _, name := range []string{"title", "plot"} {
				if value := fields[name]; value != "" {
					out.WriteString("<" + name + ">")
					xml.EscapeText(out, []byte(value))
					out.WriteString("</" + name + ">")
				}
			}
			out.Write(entry[pos:])
			return nil
		}
	}
}

// readTVText returns the decoded text and the byte offset of its closing tag.
func readTVText(d *xml.Decoder, name string) (string, int64, error) {
	var text strings.Builder
	for {
		pos := d.InputOffset()
		token, err := d.Token()
		if err != nil {
			return "", 0, err
		}
		switch token := token.(type) {
		case xml.CharData:
			text.Write(token)
		case xml.EndElement:
			return strings.TrimSpace(text.String()), pos, nil
		default:
			return "", 0, fmt.Errorf("cannot safely edit structured TV NFO %s", name)
		}
	}
}
