package runtime

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The network protocol of ViDE games. The server runs the game; a client sends
// only its input and draws what the server tells it. Messages are JSON, each
// framed by its length (4 bytes, big endian). Every message has a type "t".
//
//	client -> server  hello {v, game, name}      the first message
//	                  in {down, up}              keys that went down / up
//	server -> client  welcome {id, ...}          or reject {why}
//	                  snap {...}                 what to draw, after each update
//
// A client must have the same game (the project folder): the server sends the
// hash of its game files and refuses a client with another one.

// ProtocolVersion changes whenever messages change incompatibly.
const ProtocolVersion = 1

// DefaultPort is the TCP port of a ViDE game server.
const DefaultPort = 7777

// Frame limits.
const (
	maxClientMsg = 16 << 10 // what a client may send in one message
	maxServerMsg = 16 << 20 // what a server may send in one message
	maxKeyEvents = 64       // keys in one input message
	maxKeyName   = 16
)

type netMsg struct {
	T string `json:"t"`

	// hello
	V    int    `json:"v,omitempty"`
	Game string `json:"game,omitempty"`
	Name string `json:"name,omitempty"`

	// in
	Down []string `json:"down,omitempty"`
	Up   []string `json:"up,omitempty"`

	// welcome
	ID   int `json:"id,omitempty"`
	Rate int `json:"rate,omitempty"`

	// reject
	Why string `json:"why,omitempty"`

	// snap
	Snap *netSnap `json:"snap,omitempty"`
}

// netSnap is one update of what a client shows. Entities are sent when they
// appear or change; Gone lists the ones to forget; Order is the draw order,
// sent when it changes. Reset (a new scene) means: forget everything first.
type netSnap struct {
	Reset     bool        `json:"reset,omitempty"`
	Scene     string      `json:"scene,omitempty"` // window title, with Reset
	ViewW     int         `json:"vw,omitempty"`
	ViewH     int         `json:"vh,omitempty"`
	Pixel     bool        `json:"px,omitempty"`
	TruePixel bool        `json:"tp,omitempty"`
	Tick      uint64      `json:"tick"`
	Rate      int         `json:"rate,omitempty"`
	CamX      float64     `json:"cx"`
	CamY      float64     `json:"cy"`
	Dark      float64     `json:"dark,omitempty"`
	DarkC     [3]uint8    `json:"darkc"`
	Ents      []netEntity `json:"ents,omitempty"`
	Gone      []int       `json:"gone,omitempty"`
	Order     []int       `json:"order,omitempty"`
	Sounds    []string    `json:"sounds,omitempty"`
	Music     *string     `json:"music,omitempty"` // "" = stop
}

// netEntity is what a client needs to draw an entity.
type netEntity struct {
	ID       int      `json:"id"`
	Text     bool     `json:"txt,omitempty"`  // a Text, otherwise a Sprite
	Lamp     bool     `json:"lamp,omitempty"` // only a light (a Node that gives light): nothing to draw
	X        float64  `json:"x"`
	Y        float64  `json:"y"`
	W        float64  `json:"w"`
	H        float64  `json:"h"`
	Angle    float64  `json:"a,omitempty"`
	Flip     bool     `json:"f,omitempty"`
	Visible  bool     `json:"v,omitempty"`
	Layer    float64  `json:"l,omitempty"`
	Color    [4]uint8 `json:"c"`
	Texture  string   `json:"tex,omitempty"`
	Frame    int      `json:"fr,omitempty"`
	Label    string   `json:"s,omitempty"`
	FontSize int      `json:"fs,omitempty"`
	Light    float64  `json:"lt,omitempty"`
	LightC   [3]uint8 `json:"lc"`
}

func toNet(e *Entity) netEntity {
	return netEntity{ID: e.ID, Text: e.Kind == "Text", Lamp: e.Kind != "Text" && e.Kind != "Sprite", X: e.X, Y: e.Y, W: e.W, H: e.H, Angle: e.Angle, Flip: e.Flip,
		Visible: e.Visible, Layer: e.Layer, Color: [4]uint8{e.Color.R, e.Color.G, e.Color.B, e.Color.A},
		Texture: e.Texture, Frame: e.Frame, Label: e.Text, FontSize: e.FontSize,
		Light: e.Light, LightC: [3]uint8{e.LightColor.R, e.LightColor.G, e.LightColor.B}}
}

// apply copies n into e (a client's mirror of the entity).
func (n netEntity) apply(e *Entity) {
	e.ID, e.X, e.Y, e.W, e.H, e.Angle, e.Flip, e.Visible, e.Layer = n.ID, n.X, n.Y, n.W, n.H, n.Angle, n.Flip, n.Visible, n.Layer
	switch {
	case n.Text:
		e.Kind = "Text"
	case n.Lamp:
		e.Kind = "Node"
	default:
		e.Kind = "Sprite"
	}
	e.Color = color.RGBA{n.Color[0], n.Color[1], n.Color[2], n.Color[3]}
	e.Texture, e.Frame, e.Text, e.FontSize = n.Texture, n.Frame, n.Label, n.FontSize
	e.Light, e.LightColor = n.Light, color.RGBA{n.LightC[0], n.LightC[1], n.LightC[2], 0xff}
}

// writeMsg sends one framed message.
func writeMsg(w *bufio.Writer, m *netMsg) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var n [4]byte
	binary.BigEndian.PutUint32(n[:], uint32(len(data)))
	if _, err := w.Write(n[:]); err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	return w.Flush()
}

var errTooBig = errors.New("message too big")

// readMsg reads one framed message of at most max bytes.
func readMsg(r *bufio.Reader, max int) (*netMsg, error) {
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, err
	}
	size := int(binary.BigEndian.Uint32(n[:]))
	if size > max {
		return nil, errTooBig
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(r, data); err != nil {
		return nil, err
	}
	m := &netMsg{}
	if err := json.Unmarshal(data, m); err != nil {
		return nil, err
	}
	return m, nil
}

// validKeyName is a key name a client may send.
func validKeyName(k string) bool {
	if k == "" || len(k) > maxKeyName {
		return false
	}
	for _, r := range k {
		if r < 0x20 || r > 0x7e {
			return false
		}
	}
	return true
}

// Game hashing: the files a game is made of, so that a client knows it has
// the same game as the server.
const (
	maxHashFiles = 20_000
	maxHashBytes = 2 << 30
)

// GameHash hashes the project folder: every regular file under it (names and
// contents), except hidden ones and the saves. It is the same on every
// computer that has the same game.
func GameHash(root string) (string, error) {
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if p != root && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
			if len(files) > maxHashFiles {
				return fmt.Errorf("more than %d files in the game", maxHashFiles)
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	h := sha256.New()
	total := int64(0)
	for _, rel := range files {
		f, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00", rel)
		n, err := io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
		total += n
		if total > maxHashBytes {
			return "", fmt.Errorf("the game is larger than %d GB", maxHashBytes>>30)
		}
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
