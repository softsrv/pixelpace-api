package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"

	"github.com/softsrv/pixelpace-api/internal/course"
)

type rect struct{ X, Y, W, H int }

type tilesetJSON struct {
	Tiles []struct {
		ID     int `json:"id"`
		Frames []struct {
			X, Y, W, H int
		} `json:"frames"`
	} `json:"tiles"`
}

type sheetJSON struct {
	Frames []struct {
		Frame rect `json:"frame"`
	} `json:"frames"`
	Meta struct {
		FrameTags []struct {
			Name string `json:"name"`
			From int    `json:"from"`
		} `json:"frameTags"`
		Slices []struct {
			Name string `json:"name"`
			Keys []struct {
				Bounds rect `json:"bounds"`
			} `json:"keys"`
		} `json:"slices"`
	} `json:"meta"`
}

type sheet struct {
	img    image.Image
	frames []rect
	tags   map[string]int
	pivotX int
	pivotY int
}

func loadPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return png.Decode(f)
}

func loadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func loadSheet(art, asset string) (*sheet, error) {
	img, err := loadPNG(filepath.Join(art, asset+".png"))
	if err != nil {
		return nil, err
	}
	var js sheetJSON
	if err := loadJSON(filepath.Join(art, asset+".json"), &js); err != nil {
		return nil, err
	}
	s := &sheet{img: img, tags: map[string]int{}}
	for _, f := range js.Frames {
		s.frames = append(s.frames, f.Frame)
	}
	for _, t := range js.Meta.FrameTags {
		s.tags[t.Name] = t.From
	}
	for _, sl := range js.Meta.Slices {
		if sl.Name == "pivot" && len(sl.Keys) > 0 {
			s.pivotX, s.pivotY = sl.Keys[0].Bounds.X, sl.Keys[0].Bounds.Y
		}
	}
	return s, nil
}

// renderPNG draws pixel columns x0..x1 of the course.
func renderPNG(c *course.Course, art, out string, x0, x1, scale int, lanes, anchors bool) error {
	x0 = max(0, x0) / c.TileSize * c.TileSize
	x1 = min(c.Width*c.TileSize, x1)
	w, h := x1-x0, c.Height*c.TileSize
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	set := func(x, y int, col color.Color) { canvas.Set(x-x0, y, col) }

	type tileset struct {
		img   image.Image
		rects map[int]rect
		first int
		count int
	}
	var sets []tileset
	for _, ts := range c.Tilesets {
		img, err := loadPNG(filepath.Join(art, ts.Name+".png"))
		if err != nil {
			return err
		}
		var js tilesetJSON
		if err := loadJSON(filepath.Join(art, ts.Name+".json"), &js); err != nil {
			return err
		}
		rs := map[int]rect{}
		for _, t := range js.Tiles {
			f := t.Frames[0]
			rs[t.ID] = rect{f.X, f.Y, f.W, f.H}
		}
		sets = append(sets, tileset{img, rs, ts.FirstGID, ts.Count})
	}
	drawLayer := func(name string) error {
		for _, l := range c.Layers {
			if l.Name != name {
				continue
			}
			for ty := 0; ty < c.Height; ty++ {
				for tx := x0 / c.TileSize; tx*c.TileSize < x1; tx++ {
					g := l.Data[ty*c.Width+tx]
					if g == 0 {
						continue
					}
					found := false
					for _, ts := range sets {
						if g >= ts.first && g < ts.first+ts.count {
							r, ok := ts.rects[g-ts.first]
							if !ok {
								return fmt.Errorf("layer %s: no tile %d in tileset", name, g-ts.first)
							}
							dst := image.Rect(tx*c.TileSize-x0, ty*c.TileSize, (tx+1)*c.TileSize-x0, (ty+1)*c.TileSize)
							draw.Draw(canvas, dst, ts.img, image.Pt(r.X, r.Y), draw.Over)
							found = true
						}
					}
					if !found {
						return fmt.Errorf("layer %s: gid %d in no tileset", name, g)
					}
				}
			}
		}
		return nil
	}
	if err := drawLayer(course.LayerGround); err != nil {
		return err
	}
	if err := drawLayer(course.LayerDecor); err != nil {
		return err
	}

	sheets := map[string]*sheet{}
	for _, sp := range c.Sprites {
		s, ok := sheets[sp.Asset]
		if !ok {
			var err error
			if s, err = loadSheet(art, sp.Asset); err != nil {
				return err
			}
			sheets[sp.Asset] = s
		}
		from, ok := s.tags[sp.Tag]
		if !ok {
			return fmt.Errorf("%s has no tag %q", sp.Asset, sp.Tag)
		}
		f := s.frames[from]
		if sp.X+f.W < x0 || sp.X-f.W > x1 {
			continue
		}
		px := s.pivotX
		if sp.FlipX {
			px = f.W - 1 - s.pivotX
		}
		left, top := sp.X-px, sp.Y-s.pivotY
		for yy := 0; yy < f.H; yy++ {
			for xx := 0; xx < f.W; xx++ {
				sx := xx
				if sp.FlipX {
					sx = f.W - 1 - xx
				}
				col := s.img.At(f.X+sx, f.Y+yy)
				if _, _, _, a := col.RGBA(); a == 0 {
					continue
				}
				set(left+xx, top+yy, col)
			}
		}
	}
	if err := drawLayer(course.LayerAbove); err != nil {
		return err
	}

	if lanes {
		line := func(x int, col color.RGBA) {
			for y := 0; y < h; y++ {
				if (y/4)%2 == 0 {
					set(x, y, col)
				}
			}
		}
		for x := x0; x < x1; x += 3 {
			for i := 0; i < c.Corridor.Lanes; i++ {
				set(x, c.Corridor.LaneY(i, x), color.RGBA{255, 255, 255, 110})
			}
		}
		line(c.StartX, color.RGBA{80, 250, 123, 255})
		line(c.FinishX, color.RGBA{255, 85, 85, 255})
	}
	if anchors {
		colors := map[string]color.RGBA{
			course.AnchorDoor: {255, 255, 0, 255}, course.AnchorChimney: {200, 200, 200, 255},
			course.AnchorFishing: {0, 255, 255, 255}, course.AnchorMooring: {0, 128, 255, 255},
			course.AnchorLoiter: {255, 0, 255, 255}, course.AnchorMarker: {255, 128, 0, 255},
		}
		for _, a := range c.Anchors {
			col, ok := colors[a.Kind]
			if a.Rect != nil {
				col = color.RGBA{255, 255, 255, 255}
				if a.Kind == course.AnchorPen {
					col = color.RGBA{255, 0, 0, 255}
				}
				for x := a.Rect.X; x < a.Rect.X+a.Rect.W; x++ {
					set(x, a.Rect.Y, col)
					set(x, a.Rect.Y+a.Rect.H-1, col)
				}
				for y := a.Rect.Y; y < a.Rect.Y+a.Rect.H; y++ {
					set(a.Rect.X, y, col)
					set(a.Rect.X+a.Rect.W-1, y, col)
				}
				continue
			}
			if !ok {
				continue
			}
			for d := -2; d <= 2; d++ {
				set(a.X+d, a.Y, col)
				set(a.X, a.Y+d, col)
			}
		}
	}

	var img image.Image = canvas
	if scale > 1 {
		big := image.NewRGBA(image.Rect(0, 0, w*scale, h*scale))
		for y := 0; y < big.Bounds().Dy(); y++ {
			for x := 0; x < big.Bounds().Dx(); x++ {
				big.Set(x, y, canvas.At(x/scale, y/scale))
			}
		}
		img = big
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
