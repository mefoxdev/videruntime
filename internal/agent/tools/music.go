package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/mefoxdev/vide-formats/vtune"
	"github.com/mefoxdev/videruntime/internal/vtsynth"
)

// Vtune songs are written as text, one line per channel ("track"), one token
// per row (a sixteenth note):
//
//	C4      a note (sharps: C#4; octave 4 holds A4 = 440 Hz)
//	C4:60   a note at volume 60 (default 100)
//	.       nothing new: the note before goes on
//	-       note off: silence
//	|       a bar line, ignored (write one every 16 rows for reading)

const maxSongViewRows = 1024

var noteNames = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

func pitchName(p int) string { return fmt.Sprintf("%s%d", noteNames[p%12], p/12-1) }

func parsePitch(s string) (int, error) {
	if len(s) < 2 {
		return 0, fmt.Errorf("bad note %q", s)
	}
	base := map[byte]int{'C': 0, 'D': 2, 'E': 4, 'F': 5, 'G': 7, 'A': 9, 'B': 11}
	n, ok := base[strings.ToUpper(s[:1])[0]]
	if !ok {
		return 0, fmt.Errorf("bad note %q (use C D E F G A B, like C4 or F#3)", s)
	}
	rest := s[1:]
	switch {
	case strings.HasPrefix(rest, "#"):
		n++
		rest = rest[1:]
	case strings.HasPrefix(rest, "b") && len(rest) > 1:
		n--
		rest = rest[1:]
	}
	oct, err := strconv.Atoi(rest)
	if err != nil {
		return 0, fmt.Errorf("bad note %q: no octave", s)
	}
	p := (oct+1)*12 + n
	if p < 0 || p > 127 {
		return 0, fmt.Errorf("note %q is out of range (C-1..G9)", s)
	}
	return p, nil
}

// parseTrack turns a track line into notes.
func parseTrack(line string) ([]vtune.Note, error) {
	var out []vtune.Note
	for _, tok := range strings.Fields(line) {
		switch tok {
		case "|":
			continue
		case ".":
			out = append(out, vtune.Note{Pitch: -1, Volume: 100})
			continue
		case "-":
			out = append(out, vtune.Note{Pitch: -1, Volume: 0})
			continue
		}
		vol := 100
		if i := strings.IndexByte(tok, ':'); i > 0 {
			v, err := strconv.Atoi(tok[i+1:])
			if err != nil || v < 0 || v > 100 {
				return nil, fmt.Errorf("bad volume in %q (0..100)", tok)
			}
			vol, tok = v, tok[:i]
		}
		p, err := parsePitch(tok)
		if err != nil {
			return nil, err
		}
		out = append(out, vtune.Note{Pitch: p, Volume: vol})
	}
	return out, nil
}

func formatCell(n vtune.Note) string {
	switch {
	case n.Pitch >= 0 && n.Volume != 100:
		return fmt.Sprintf("%s:%d", pitchName(n.Pitch), n.Volume)
	case n.Pitch >= 0:
		return pitchName(n.Pitch)
	case n.Volume == 0:
		return "-"
	}
	return "."
}

func (b *Box) vtuneTools() []Tool {
	path := [3]string{"path", "string", "the .vtune file"}
	return []Tool{
		{
			Name: "song_view", Kind: Read,
			Description: "Show a .vtune song: tempo, channels (instruments), play order, and every pattern as text tracks (one line per channel, one token per sixteenth note: C4, C#4:60 with volume, '.' holds, '-' silence, '|' every 16 rows).",
			Schema:      schema([]string{"path"}, path),
			Run:         b.songView,
		},
		{
			Name: "song_new", Kind: Write,
			Description: `Create a new .vtune song. channels is a list like [{"name":"lead","wave":"square","volume":70,"duty":25},{"name":"bass","wave":"triangle","volume":80},{"name":"drums","wave":"noise","volume":50,"env":{"a":0,"d":80,"s":0,"r":20}}]. Waves: sine, square, triangle, saw, noise; at most 8 channels. Then write patterns with song_pattern.`,
			Schema: schemaObj([]string{"path", "channels"}, path,
				[3]string{"title", "string", "the song's title"}, [3]string{"bpm", "integer", "tempo, 20..400, default 120"},
				[3]string{"channels", "array", "the instruments"}),
			Run: b.songNew,
		},
		{
			Name: "song_pattern", Kind: Write,
			Description: `Create or replace a pattern of a song. tracks maps a channel (its name or number) to its line, like {"lead":"C5 . E5 . G5 . . . | ...","bass":"C3 . . . G2 . . ."}. Channels not given are kept (or silent in a new pattern). rows is the length (default: the longest track, at least 16). A new pattern is added to the end of the play order unless order is false.`,
			Schema: schemaObj([]string{"path", "pattern", "tracks"}, path,
				[3]string{"pattern", "string", "the pattern's name (or number)"},
				[3]string{"tracks", "object", "channel -> track line"},
				[3]string{"rows", "integer", "the number of rows"},
				[3]string{"order", "boolean", "add a new pattern to the play order, default true"}),
			Run: b.songPattern,
		},
		{
			Name: "song_set", Kind: Write,
			Description: `Change a song's settings: title, bpm, loop, order (pattern numbers or names in play order), channels (the whole list, as in song_new; patterns are cut or padded to the new number of channels), remove_pattern (name or number).`,
			Schema: schemaObj([]string{"path"}, path,
				[3]string{"title", "string", ""}, [3]string{"bpm", "integer", ""}, [3]string{"loop", "boolean", ""},
				[3]string{"order", `{"type":"array","items":{"type":["string","integer"]},"description":"pattern names or numbers in play order"}`, ""}, [3]string{"channels", "array", "all channels"},
				[3]string{"remove_pattern", "string", "a pattern to delete"}),
			Run: b.songSet,
		},
	}
}

func (b *Box) loadSong(p string) (string, *vtune.Song, error) {
	rel, err := relPath(p)
	if err != nil {
		return "", nil, err
	}
	if !strings.HasSuffix(strings.ToLower(rel), vtune.Ext) {
		return rel, nil, fmt.Errorf("%s is not a %s song", rel, vtune.Ext)
	}
	data, err := b.Root.ReadFile(rel, vtune.MaxFileBytes)
	if err != nil {
		return rel, nil, err
	}
	s, err := vtune.Unmarshal(data)
	return rel, s, err
}

func (b *Box) saveSong(rel string, s *vtune.Song, create bool) error {
	data, err := vtune.Marshal(s)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if create {
		err = b.Root.CreateNew(rel, data)
	} else {
		err = b.Root.WriteFile(rel, data)
	}
	if err != nil {
		return err
	}
	b.wrote(rel)
	return nil
}

func (b *Box) songView(_ context.Context, args json.RawMessage) Result {
	var a struct{ Path string }
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	_, s, err := b.loadSong(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	var sb strings.Builder
	rows := vtsynth.TotalRows(s)
	fmt.Fprintf(&sb, "%q, %d bpm (4 rows a beat), loop %v, %d rows = %.1f s\n", s.Title, s.BPM, s.Loop, rows, float64(rows)*60/float64(s.BPM*4))
	sb.WriteString("channels:\n")
	for i, c := range s.Channels {
		cj, _ := json.Marshal(c)
		fmt.Fprintf(&sb, "  %d %s\n", i, cj)
	}
	var order []string
	for _, o := range s.Order {
		order = append(order, fmt.Sprintf("%d:%s", o, s.Patterns[o].Name))
	}
	fmt.Fprintf(&sb, "order: %s\n", strings.Join(order, " "))
	shown := 0
	for pi, p := range s.Patterns {
		fmt.Fprintf(&sb, "pattern %d %q, %d rows:\n", pi, p.Name, len(p.Rows))
		if shown+len(p.Rows) > maxSongViewRows {
			sb.WriteString("  (not shown, the song is long)\n")
			continue
		}
		shown += len(p.Rows)
		for ci, c := range s.Channels {
			fmt.Fprintf(&sb, "  %s:", c.Name)
			for r, row := range p.Rows {
				if r > 0 && r%16 == 0 {
					sb.WriteString(" |")
				}
				sb.WriteString(" " + formatCell(row[ci]))
			}
			sb.WriteString("\n")
		}
	}
	return Text("%s", sb.String())
}

func decodeChannels(raw json.RawMessage) ([]vtune.Channel, error) {
	var ch []vtune.Channel
	if err := json.Unmarshal(raw, &ch); err != nil {
		return nil, fmt.Errorf("channels: %v", err)
	}
	for i := range ch {
		if ch[i].Name == "" {
			ch[i].Name = fmt.Sprintf("Ch%d", i+1)
		}
		if ch[i].Wave == "" {
			ch[i].Wave = vtune.Square
		}
	}
	return ch, nil
}

func (b *Box) songNew(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path, Title string
		BPM         int
		Channels    json.RawMessage
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, err := relPath(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	if !strings.HasSuffix(strings.ToLower(rel), vtune.Ext) {
		return Fail("the name must end in %s", vtune.Ext)
	}
	ch, err := decodeChannels(a.Channels)
	if err != nil {
		return Fail("%v", err)
	}
	s := vtune.New()
	s.Channels = ch
	if a.Title != "" {
		s.Title = a.Title
	}
	if a.BPM != 0 {
		s.BPM = a.BPM
	}
	s.Patterns, s.Order = nil, nil
	if err := b.saveSong(rel, s, true); err != nil {
		return Fail("cannot create %s: %v", rel, err)
	}
	return Text("created %s with %d channel(s); now add patterns", rel, len(ch))
}

func findPattern(s *vtune.Song, name string) int {
	for i, p := range s.Patterns {
		if p.Name == name {
			return i
		}
	}
	if i, err := strconv.Atoi(name); err == nil && i >= 0 && i < len(s.Patterns) {
		return i
	}
	return -1
}

func findChannel(s *vtune.Song, name string) int {
	for i, c := range s.Channels {
		if c.Name == name {
			return i
		}
	}
	if i, err := strconv.Atoi(name); err == nil && i >= 0 && i < len(s.Channels) {
		return i
	}
	return -1
}

func (b *Box) songPattern(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path, Pattern string
		Tracks        map[string]string
		Rows          int
		Order         *bool
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, s, err := b.loadSong(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	tracks := map[int][]vtune.Note{}
	longest := 0
	for name, line := range a.Tracks {
		ci := findChannel(s, name)
		if ci < 0 {
			return Fail("no channel %q", name)
		}
		notes, err := parseTrack(line)
		if err != nil {
			return Fail("track %s: %v", name, err)
		}
		tracks[ci] = notes
		longest = max(longest, len(notes))
	}
	pi := findPattern(s, a.Pattern)
	isNew := pi < 0
	if isNew {
		if len(s.Patterns) >= vtune.MaxPatterns {
			return Fail("the song has %d patterns already", vtune.MaxPatterns)
		}
		s.Patterns = append(s.Patterns, vtune.Pattern{Name: a.Pattern})
		pi = len(s.Patterns) - 1
	}
	p := &s.Patterns[pi]
	rows := a.Rows
	if rows == 0 {
		rows = max(longest, len(p.Rows), 16)
	}
	if rows > vtune.MaxRows {
		return Fail("at most %d rows", vtune.MaxRows)
	}
	grid := make([][]vtune.Note, rows)
	for r := range grid {
		grid[r] = make([]vtune.Note, len(s.Channels))
		for c := range grid[r] {
			grid[r][c] = vtune.Note{Pitch: -1, Volume: 100}
			if r < len(p.Rows) {
				grid[r][c] = p.Rows[r][c]
			}
			if t, ok := tracks[c]; ok {
				if r < len(t) {
					grid[r][c] = t[r]
				} else {
					grid[r][c] = vtune.Note{Pitch: -1, Volume: 100}
				}
			}
		}
	}
	p.Rows = grid
	if isNew && (a.Order == nil || *a.Order) {
		s.Order = append(s.Order, pi)
	}
	if err := b.saveSong(rel, s, false); err != nil {
		return Fail("not saved: %v", err)
	}
	what := "replaced"
	if isNew {
		what = "added"
	}
	return Text("%s pattern %d %q (%d rows) in %s", what, pi, a.Pattern, rows, rel)
}

func (b *Box) songSet(_ context.Context, args json.RawMessage) Result {
	var a struct {
		Path, Title   string
		BPM           int
		Loop          *bool
		Order         []json.RawMessage
		Channels      json.RawMessage
		RemovePattern string `json:"remove_pattern"`
	}
	if err := decode(args, &a); err != nil {
		return Fail("%v", err)
	}
	rel, s, err := b.loadSong(a.Path)
	if err != nil {
		return Fail("%v", err)
	}
	if a.Title != "" {
		s.Title = a.Title
	}
	if a.BPM != 0 {
		s.BPM = a.BPM
	}
	if a.Loop != nil {
		s.Loop = *a.Loop
	}
	if len(a.Channels) > 0 {
		ch, err := decodeChannels(a.Channels)
		if err != nil {
			return Fail("%v", err)
		}
		for pi := range s.Patterns {
			for r, row := range s.Patterns[pi].Rows {
				nr := make([]vtune.Note, len(ch))
				for c := range nr {
					nr[c] = vtune.Note{Pitch: -1, Volume: 100}
					if c < len(row) {
						nr[c] = row[c]
					}
				}
				s.Patterns[pi].Rows[r] = nr
			}
		}
		s.Channels = ch
	}
	if a.RemovePattern != "" {
		pi := findPattern(s, a.RemovePattern)
		if pi < 0 {
			return Fail("no pattern %q", a.RemovePattern)
		}
		s.Patterns = append(s.Patterns[:pi], s.Patterns[pi+1:]...)
		var order []int
		for _, o := range s.Order {
			if o == pi {
				continue
			}
			if o > pi {
				o--
			}
			order = append(order, o)
		}
		s.Order = order
	}
	if a.Order != nil {
		var order []int
		for _, raw := range a.Order {
			var name string
			if json.Unmarshal(raw, &name) != nil {
				name = string(raw)
			}
			pi := findPattern(s, name)
			if pi < 0 {
				return Fail("order: no pattern %s", raw)
			}
			order = append(order, pi)
		}
		s.Order = order
	}
	if err := b.saveSong(rel, s, false); err != nil {
		return Fail("not saved: %v", err)
	}
	return Text("changed %s", rel)
}
