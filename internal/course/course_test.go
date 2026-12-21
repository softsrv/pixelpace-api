package course

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustGenerate(t *testing.T, p Params) *Course {
	t.Helper()
	c, err := Generate(p)
	if err != nil {
		t.Fatalf("Generate(%+v): %v", p, err)
	}
	return c
}

func encode(t *testing.T, c *Course) []byte {
	t.Helper()
	data, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGenerateIsDeterministic(t *testing.T) {
	p := Params{Seed: 99, LengthMeters: 2000, Lanes: 6, Season: Summer, Biome: Mixed}
	a, b := encode(t, mustGenerate(t, p)), encode(t, mustGenerate(t, p))
	if !bytes.Equal(a, b) {
		t.Fatal("the same params gave two different courses")
	}
	p.Seed++
	if bytes.Equal(a, encode(t, mustGenerate(t, p))) {
		t.Fatal("a different seed gave the same course")
	}
}

// TestGolden pins the output for fixed inputs. If it fails, your change
// alters existing courses: bump Version in params.go and update the hash.
func TestGolden(t *testing.T) {
	const want = "26f1d83d3c1807ab8d731a614c1fbbcdd5109a18cf6a959534607bedfbdebaba"
	sum := sha256.Sum256(encode(t, mustGenerate(t, Params{Seed: 2026, LengthMeters: 1000, Lanes: 4, Season: Summer, Biome: Mixed})))
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Fatalf("course output changed (got %s): bump course.Version and update the hash in TestGolden", got)
	}
}

func TestValidate(t *testing.T) {
	ok := Params{LengthMeters: 500, Lanes: 1, Season: Winter, Biome: Woodland}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid params: %v", err)
	}
	for _, p := range []Params{
		{LengthMeters: 499, Lanes: 1, Season: Summer, Biome: Mixed},
		{LengthMeters: 10001, Lanes: 1, Season: Summer, Biome: Mixed},
		{LengthMeters: 1000, Lanes: 0, Season: Summer, Biome: Mixed},
		{LengthMeters: 1000, Lanes: 9, Season: Summer, Biome: Mixed},
		{LengthMeters: 1000, Lanes: 2, Season: "monsoon", Biome: Mixed},
		{LengthMeters: 1000, Lanes: 2, Season: Summer, Biome: "desert"},
	} {
		if _, err := Generate(p); !errors.Is(err, ErrInvalidParams) {
			t.Errorf("Generate(%+v) = %v, want ErrInvalidParams", p, err)
		}
	}
}

func TestRiverWidensWithLanes(t *testing.T) {
	across := func(lanes int) int {
		c := mustGenerate(t, Params{Seed: 5, LengthMeters: 500, Lanes: lanes, Season: Summer, Biome: Mixed})
		water := 0
		col := c.StartX / TileSize
		for y := 0; y < c.Height; y++ {
			if g := c.Layers[0].Data[y*c.Width+col]; g < tilesets[tsLand].FirstGID || (g >= gid(tsLand, 44) && g < gid(tsLand, 60)) {
				water++
			}
		}
		return water
	}
	first, prev := across(1), 0
	for lanes := 1; lanes <= MaxLanes; lanes++ {
		w := across(lanes)
		if w < prev {
			t.Errorf("%d lanes: %d water tiles across, narrower than %d", lanes, w, prev)
		}
		prev = w
	}
	if prev <= first {
		t.Errorf("8 lanes: %d water tiles across, not wider than 1 lane's %d", prev, first)
	}
}

// TestInvariants generates many courses and checks what must always hold.
// Generate itself fails if any tile has no art.
func TestInvariants(t *testing.T) {
	var cases []Params
	for seed := uint64(1); seed <= 12; seed++ {
		for _, biome := range []Biome{Farmland, Woodland, Mixed} {
			cases = append(cases, Params{
				Seed:         seed * 7919,
				LengthMeters: []int{500, 1000, 2000, 5000}[seed%4],
				Lanes:        int(seed%MaxLanes) + 1,
				Season:       []Season{Spring, Summer, Autumn, Winter}[seed%4],
				Biome:        biome,
			})
		}
	}
	cases = append(cases, Params{Seed: 1, LengthMeters: MaxLengthMeters, Lanes: MaxLanes, Season: Summer, Biome: Farmland})
	for _, p := range cases {
		t.Run(fmt.Sprintf("%d-%dm-%dlanes-%s-%s", p.Seed, p.LengthMeters, p.Lanes, p.Season, p.Biome), func(t *testing.T) {
			c := mustGenerate(t, p)
			if c.FinishX-c.StartX != p.LengthMeters*PixelsPerMeter {
				t.Fatalf("start to finish is %d px, want %d", c.FinishX-c.StartX, p.LengthMeters*PixelsPerMeter)
			}
			if len(c.Corridor.Top) != c.Width+1 {
				t.Fatalf("corridor has %d tops, want %d", len(c.Corridor.Top), c.Width+1)
			}
			for _, l := range c.Layers {
				if len(l.Data) != c.Width*c.Height {
					t.Fatalf("layer %s has %d cells, want %d", l.Name, len(l.Data), c.Width*c.Height)
				}
			}
			ground, decor := c.Layers[0].Data, c.Layers[1].Data
			// The lanes are open water on every column, with nothing in them.
			lanes := func(x int) (int, int) {
				return c.Corridor.LaneY(0, x) - LaneWidth/2, c.Corridor.LaneY(p.Lanes-1, x) + LaneWidth/2
			}
			for x := 0; x < c.Width; x++ {
				for _, px := range []int{x * TileSize, x*TileSize + TileSize - 1} {
					top, bottom := lanes(px)
					for y := top / TileSize; y <= (bottom-1)/TileSize; y++ {
						if g := ground[y*c.Width+x]; g >= tilesets[tsLand].FirstGID {
							t.Fatalf("lane tile %d,%d is not water (gid %d)", x, y, g)
						}
						if decor[y*c.Width+x] != 0 {
							t.Fatalf("lane tile %d,%d has a dock or fence", x, y)
						}
					}
				}
			}
			for _, s := range c.Sprites {
				if s.X < 0 || s.Y < 0 || s.X >= c.Width*TileSize || s.Y >= c.Height*TileSize+TileSize {
					t.Fatalf("sprite %s/%s off the map at %d,%d", s.Asset, s.Tag, s.X, s.Y)
				}
				if top, bottom := lanes(s.X); s.Y >= top-4 && s.Y < bottom+4 {
					t.Fatalf("sprite %s/%s in the lanes at %d,%d", s.Asset, s.Tag, s.X, s.Y)
				}
			}
			for _, a := range c.Anchors {
				if a.Feature < -1 || a.Feature >= len(c.Features) {
					t.Fatalf("anchor %s has feature %d of %d", a.Kind, a.Feature, len(c.Features))
				}
			}
		})
	}
}

// artDir is a pixelpace-art export checked out next to this repo.
const artDir = "../../../pixelpace-art/dist"

// TestCatalogMatchesArt checks the catalog against the art export, so a
// renamed tag or a resized sprite fails here and not in an app.
// It skips without a pixelpace-art checkout.
func TestCatalogMatchesArt(t *testing.T) {
	if _, err := os.Stat(filepath.Join(artDir, "manifest.json")); err != nil {
		t.Skip("no pixelpace-art export at", artDir)
	}
	for _, ts := range tilesets {
		data, err := os.ReadFile(filepath.Join(artDir, ts.Name+".json"))
		if err != nil {
			t.Fatalf("%s: %v", ts.Name, err)
		}
		var js struct{ Count int }
		if err := json.Unmarshal(data, &js); err != nil {
			t.Fatal(err)
		}
		if js.Count != ts.Count {
			t.Errorf("%s has %d tiles in the art, %d in the catalog", ts.Name, js.Count, ts.Count)
		}
	}
}

func TestStreamsAreIndependent(t *testing.T) {
	a, b := stream(1, "farms"), stream(1, "farms")
	for range 100 {
		if a.next() != b.next() {
			t.Fatal("one label gave two sequences")
		}
	}
	if stream(1, "farms").next() == stream(1, "wild").next() {
		t.Fatal("two labels gave the same sequence")
	}
	n := noise(1, "g", 3, 4)
	if again := noise(1, "g", 3, 4); again != n || noise(1, "g", 4, 3) == n {
		t.Fatal("noise is not a stable function of position")
	}
}

func TestSeedTravelsAsString(t *testing.T) {
	data, err := json.Marshal(Params{Seed: 1<<63 + 1, LengthMeters: 500, Lanes: 1, Season: Summer, Biome: Mixed})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"seed":"9223372036854775809"`) {
		t.Fatalf("seed not a string: %s", data)
	}
}
