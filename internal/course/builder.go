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
	free     cell = iota
	water         // any tile with a water corner
	reserved      // kept clear: start and finish banks, bridge approaches
	path
	structure
	pen
	field
	plant
	prop
)

// side of the river.
type side int

const (
	north side = iota
	south
)

var sides = []side{north, south}

func (s side) String() string {
	if s == north {
		return "north"
	}
	return "south"
}

// facing is the compass direction from side s's bank toward the water.
func (s side) facing() string {
	if s == north {
		return "s"
	}
	return "n"
}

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

	river  river
	zones  [2][]zone
	alleys []alley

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

func (b *builder) cell(x, y int) cell {
	if !b.inTile(x, y) {
		return reserved
	}
	return b.cells[y*b.w+x]
}

func (b *builder) setCell(x, y int, c cell) {
	if b.inTile(x, y) {
		b.cells[y*b.w+x] = c
	}
}

// rectFree reports whether every tile of the rect is free.
func (b *builder) rectFree(x, y, w, h int) bool {
	for ty := y; ty < y+h; ty++ {
		for tx := x; tx < x+w; tx++ {
			if b.cell(tx, ty) != free {
				return false
			}
		}
	}
	return true
}

func (b *builder) fillCells(x, y, w, h int, c cell) {
	for ty := y; ty < y+h; ty++ {
		for tx := x; tx < x+w; tx++ {
			b.setCell(tx, ty, c)
		}
	}
}

// canDirt reports whether corner (x, y) can become dirt: no water corner
// next to it, because a tile can't mix water, dirt and grass.
func (b *builder) canDirt(x, y int) bool {
	if x < 1 || y < 1 || x > b.w-1 || y > b.h-1 {
		return false
	}
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if b.corner(x+dx, y+dy).water() {
				return false
			}
		}
	}
	return true
}

// path lays a dirt path along a straight line of corners, marking the tiles
// it touches. It stops where the ground can't take dirt and returns the
// corners it laid.
func (b *builder) path(x0, y0, x1, y1 int) [][2]int {
	dx, dy := sign(x1-x0), sign(y1-y0)
	var laid [][2]int
	for x, y := x0, y0; ; x, y = x+dx, y+dy {
		if !b.canDirt(x, y) || b.blocked(x, y) {
			break
		}
		b.lay(x, y)
		laid = append(laid, [2]int{x, y})
		if x == x1 && y == y1 {
			break
		}
	}
	return laid
}

// pathAlong lays a path along corner columns x0..x1, at corner row y(x)
// on each column, stepping up or down where y changes. Corners that can't
// take dirt are skipped. It returns the polyline it laid, in corners.
func (b *builder) pathAlong(x0, x1 int, y func(x int) int) [][2]int {
	var pts [][2]int
	prev := y(x0)
	for x := x0; x <= x1; x++ {
		cy := y(x)
		for _, py := range []int{prev, cy} {
			if b.canDirt(x, py) && !b.blocked(x, py) {
				b.lay(x, py)
			}
		}
		if len(pts) == 0 || pts[len(pts)-1][1] != cy || x == x1 {
			pts = append(pts, [2]int{x, cy})
		}
		prev = cy
	}
	return pts
}

func (b *builder) lay(x, y int) {
	b.setCorner(x, y, dirt)
	for ty := y - 1; ty <= y; ty++ {
		for tx := x - 1; tx <= x; tx++ {
			if c := b.cell(tx, ty); c == free || c == reserved {
				b.setCell(tx, ty, path)
			}
		}
	}
}

// blocked reports whether a tile around corner (x, y) holds something a
// path can't run through.
func (b *builder) blocked(x, y int) bool {
	for ty := y - 1; ty <= y; ty++ {
		for tx := x - 1; tx <= x; tx++ {
			switch b.cell(tx, ty) {
			case structure, pen, field, prop, plant:
				return true
			}
		}
	}
	return false
}

// pathAnchor records a laid path as a walkable polyline, in pixels.
func (b *builder) pathAnchor(laid [][2]int, feature int) {
	if len(laid) < 2 {
		return
	}
	pts := [][2]int{laid[0]}
	for i := 1; i < len(laid)-1; i++ {
		a, c := laid[i-1], laid[i+1]
		if (laid[i][0]-a[0])*(c[1]-laid[i][1]) != (laid[i][1]-a[1])*(c[0]-laid[i][0]) {
			pts = append(pts, laid[i]) // a bend
		}
	}
	pts = append(pts, laid[len(laid)-1])
	for i := range pts {
		pts[i] = [2]int{pts[i][0] * TileSize, pts[i][1] * TileSize}
	}
	b.anchor(Anchor{Kind: AnchorPath, X: pts[0][0], Y: pts[0][1], Points: pts, Feature: feature})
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

// place puts a sheet's sprite standing on the foot rect whose top-left tile
// is (tx, ty) and marks the rect as c. It returns the sprite's pivot.
func (b *builder) place(s sheetDef, tag string, tx, ty int, c cell, flip bool, feature int) (int, int) {
	left := tx*TileSize + (s.footW*TileSize-s.w)/2
	top := (ty+s.footH)*TileSize - s.h
	x, y := left+s.pivotX, top+s.pivotY
	b.sprite(Sprite{Asset: s.asset, Tag: tag, X: x, Y: y, FlipX: flip, Feature: feature})
	b.fillCells(tx, ty, s.footW, s.footH, c)
	return x, y
}

// tryPlace places s at (tx, ty) if its foot is free.
func (b *builder) tryPlace(s sheetDef, tag string, tx, ty int, c cell, flip bool, feature int) bool {
	if !b.rectFree(tx, ty, s.footW, s.footH) {
		return false
	}
	b.place(s, tag, tx, ty, c, flip, feature)
	return true
}

func (b *builder) sprite(s Sprite) { b.sprites = append(b.sprites, s) }
func (b *builder) anchor(a Anchor) { b.anchors = append(b.anchors, a) }
func (b *builder) feature(f Feature) int {
	b.features = append(b.features, f)
	return len(b.features) - 1
}

// tileRect converts a tile rect to pixels.
func tileRect(x, y, w, h int) Rect {
	return Rect{X: x * TileSize, Y: y * TileSize, W: w * TileSize, H: h * TileSize}
}

// fence draws a fence or wall around the tile rect (x, y, w, h): the rect
// includes the fence line. A gate goes in the bottom edge at gateX unless
// gateX < 0.
func (b *builder) fence(x, y, w, h, base, gateX int) {
	x1, y1 := x+w-1, y+h-1
	for ty := y; ty <= y1; ty++ {
		for tx := x; tx <= x1; tx++ {
			if tx != x && tx != x1 && ty != y && ty != y1 {
				continue
			}
			mask := 0
			if ty > y && (tx == x || tx == x1) {
				mask |= 1 // north
			}
			if tx < x1 && (ty == y || ty == y1) {
				mask |= 2 // east
			}
			if ty < y1 && (tx == x || tx == x1) {
				mask |= 4 // south
			}
			if tx > x && (ty == y || ty == y1) {
				mask |= 8 // west
			}
			id := base + mask
			if ty == y1 && tx == gateX && base == fenceWood {
				id = gateClosed
			}
			b.decor[ty*b.w+tx] = gid(tsFence, id)
		}
	}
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
