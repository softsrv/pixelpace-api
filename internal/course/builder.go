package course

import (
	"fmt"
	"sort"
)

// Terrain levels of a tile corner, lowest first (the pixelpace-art land
// README). The ground layer is made from corner levels at the end.
type level uint8

const (
	deep level = iota
	mid
	shallow
	dirt
	grass
)

func (l level) water() bool { return l <= shallow }

// cell says what a tile is used for, so features don't overlap.
type cell uint8

const (
	free  cell = iota
	water      // any tile with a water corner
)

// builder holds a course while it is being made. Tiles are (x, y) with
// 0 <= x < w and 0 <= y < h; corners are (x, y) with x <= w and y <= h, the
// top-left corner of tile (x, y) being corner (x, y).
type builder struct {
	p    Params
	w, h int

	corners []level // (w+1)*(h+1)
	cells   []cell  // w*h
	decor   []int   // w*h gids
	above   []int   // w*h gids
	fields  []int   // w*h farm crop + 1, 0 for none

	river river

	sprites  []Sprite
	anchors  []Anchor
	features []Feature

	startX, finishX int
}

func newBuilder(p Params, w, h int) *builder {
	b := &builder{
		p: p, w: w, h: h,
		corners: make([]level, (w+1)*(h+1)),
		cells:   make([]cell, w*h),
		decor:   make([]int, w*h),
		above:   make([]int, w*h),
		fields:  make([]int, w*h),
	}
	for i := range b.corners {
		b.corners[i] = grass
	}
	return b
}

func (b *builder) inTile(x, y int) bool   { return x >= 0 && y >= 0 && x < b.w && y < b.h }
func (b *builder) inCorner(x, y int) bool { return x >= 0 && y >= 0 && x <= b.w && y <= b.h }

func (b *builder) corner(x, y int) level {
	x = max(0, min(x, b.w))
	y = max(0, min(y, b.h))
	return b.corners[y*(b.w+1)+x]
}

func (b *builder) setCorner(x, y int, l level) {
	if b.inCorner(x, y) {
		b.corners[y*(b.w+1)+x] = l
	}
}

func (b *builder) setCell(x, y int, c cell) {
	if b.inTile(x, y) {
		b.cells[y*b.w+x] = c
	}
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}

// finish turns corners, fields and overlays into layers and sorts sprites
// into drawing order.
func (b *builder) finish() (*Course, error) {
	ground := make([]int, b.w*b.h)
	for y := 0; y < b.h; y++ {
		for x := 0; x < b.w; x++ {
			if f := b.fields[y*b.w+x]; f > 0 {
				ground[y*b.w+x] = gid(tsFarm, f-1)
				continue
			}
			g, err := groundTile(b.p.Seed, x, y, b.corner(x, y), b.corner(x+1, y), b.corner(x, y+1), b.corner(x+1, y+1))
			if err != nil {
				return nil, fmt.Errorf("tile %d,%d: %w", x, y, err)
			}
			ground[y*b.w+x] = g
		}
	}
	sort.SliceStable(b.sprites, func(i, j int) bool {
		si, sj := b.sprites[i], b.sprites[j]
		if si.Y != sj.Y {
			return si.Y < sj.Y
		}
		return si.X < sj.X
	})
	// Lanes sit in the middle of the corridor, below its padding.
	pad := (corridorTiles(b.p.Lanes)*TileSize - b.p.Lanes*LaneWidth) / 2
	top := make([]int, b.w+1)
	for x := range top {
		top[x] = b.river.corrT[x]*TileSize + pad
	}
	return &Course{
		Version:        Version,
		Params:         b.p,
		TileSize:       TileSize,
		PixelsPerMeter: PixelsPerMeter,
		Width:          b.w,
		Height:         b.h,
		StartX:         b.startX,
		FinishX:        b.finishX,
		Corridor:       Corridor{Lanes: b.p.Lanes, LaneWidth: LaneWidth, Top: top},
		Tilesets:       append([]Tileset(nil), tilesets...),
		Layers: []Layer{
			{Name: LayerGround, Data: ground},
			{Name: LayerDecor, Data: b.decor},
			{Name: LayerAbove, Data: b.above},
		},
		Sprites:  b.sprites,
		Anchors:  b.anchors,
		Features: b.features,
	}, nil
}

// groundTile picks the tile for four corner levels, or fails if the art has
// no tile for that mix (more than two levels, or two that never meet).
func groundTile(seed uint64, x, y int, tl, tr, bl, br level) (int, error) {
	lo, hi := min(tl, tr, bl, br), max(tl, tr, bl, br)
	for _, l := range []level{tl, tr, bl, br} {
		if l != lo && l != hi {
			return 0, fmt.Errorf("three terrain levels %d %d %d %d", tl, tr, bl, br)
		}
	}
	mask := func(l level) int {
		m := 0
		if tl == l {
			m |= 1
		}
		if tr == l {
			m |= 2
		}
		if bl == l {
			m |= 4
		}
		if br == l {
			m |= 8
		}
		return m
	}
	n := noise(seed, "ground", x, y)
	if lo == hi {
		switch lo {
		case deep:
			return gid(tsWater, 31), nil
		case mid:
			return gid(tsWater, 0), nil
		case shallow:
			return gid(tsWater, 15), nil
		case dirt:
			if n%8 == 0 {
				return gid(tsLand, 41+int(n/8%3)), nil
			}
			return gid(tsLand, 40), nil
		default:
			if n%10 == 0 {
				return gid(tsLand, 35+int(n/10%5)), nil
			}
			return gid(tsLand, 32+int(n%3)), nil
		}
	}
	switch {
	case lo == mid && hi == shallow:
		return gid(tsWater, mask(shallow)), nil
	case lo == deep && hi == mid:
		return gid(tsWater, 16+mask(deep)), nil
	case lo == shallow && hi == dirt:
		return gid(tsLand, mask(dirt)), nil
	case lo == dirt && hi == grass:
		return gid(tsLand, 16+mask(grass)), nil
	case lo == shallow && hi == grass:
		return gid(tsLand, 44+mask(grass)), nil
	}
	return 0, fmt.Errorf("no tile between levels %d and %d", lo, hi)
}
