package course

import (
	"fmt"
	"strconv"
)

// farms builds every farm zone.
func (b *builder) farms(r *rng) {
	for _, s := range sides {
		for i, z := range b.zones[s] {
			if z.kind == zoneFarm {
				b.farm(r.fork(fmt.Sprintf("%s-%d", s, i)), s, z)
			}
		}
	}
}

func (b *builder) pickFarmKind(r *rng) farmKind {
	weights := make([]int, len(farmKinds))
	for i, k := range farmKinds {
		weights[i] = k.weight[b.p.Biome]
		if b.p.Season == Winter && !k.winter {
			weights[i] = 0
		}
	}
	return farmKinds[r.pick(weights)]
}

// region is the land a farm may use: tile columns x0..x1-1 and rows
// y0..y1-1.
type region struct{ x0, x1, y0, y1 int }

// spot finds a free w*h rect (with a one-tile free margin) in reg, trying
// random positions first and then scanning, so it finds room if any.
func (b *builder) spot(r *rng, reg region, w, h int) (int, int, bool) {
	fits := func(x, y int) bool {
		return x >= reg.x0 && x+w <= reg.x1 && y >= reg.y0 && y+h <= reg.y1 && b.rectFree(x-1, y-1, w+2, h+2)
	}
	if reg.x1-reg.x0 < w || reg.y1-reg.y0 < h {
		return 0, 0, false
	}
	for range 24 {
		x, y := r.between(reg.x0, reg.x1-w), r.between(reg.y0, reg.y1-h)
		if fits(x, y) {
			return x, y, true
		}
	}
	for y := reg.y0; y+h <= reg.y1; y++ {
		for x := reg.x0; x+w <= reg.x1; x++ {
			if fits(x, y) {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

func (b *builder) farm(r *rng, s side, z zone) {
	kind := b.pickFarmKind(r)
	edge := b.bankEdge(s, z.x0, z.x1)
	// A strip of bank is left wild, for reeds, willows and anglers.
	near := inland(s, edge, r.between(2, 4))
	far := inland(s, edge, min(b.landWidth(s, edge)-2, r.between(18, 24)))
	reg := region{z.x0 + 1, z.x1 - 1, min(near, far), max(near, far) + 1}
	if reg.x1-reg.x0 < 14 || reg.y1-reg.y0 < 12 {
		return
	}
	fid := b.feature(Feature{Kind: "farm:" + kind.name, Side: s.String(), Rect: tileRect(reg.x0, reg.y0, reg.x1-reg.x0, reg.y1-reg.y0)})

	// A track up from the river to the farmyard, and a yard path along the
	// front of the farmhouse.
	tx := r.between(reg.x0+6, reg.x1-6)
	py := b.riverside(s, tx)
	yard := inland(s, py, r.between(7, 10))
	track := b.path(tx, py, tx, yard)
	b.pathAnchor(track, fid)
	if len(track) > 0 {
		b.anchor(Anchor{Kind: AnchorFishing, X: tx * TileSize, Y: py * TileSize, Facing: s.facing(), Feature: fid})
	}
	dir := 1
	if r.chance(50) {
		dir = -1
	}
	yx := tx + dir*r.between(8, 12)
	b.pathAnchor(b.path(tx, yard, yx, yard), fid)
	home := pickOf(r, allCottages)
	if r.chance(40) {
		home = pickOf(r, allHouses)
	}
	// The farmhouse and barn front the yard path, on one side of it or the
	// other, the barn sometimes end-on.
	group := []building{home}
	if r.chance(kind.barn) {
		group = append(group, pickOf(r, barns))
	}
	next := func() (building, bool) {
		if len(group) == 0 {
			return building{}, false
		}
		bd := group[0]
		group = group[1:]
		return bd, true
	}
	yardAt := func(int) int { return yard }
	b.alongRow(r, frontage{next: next, endOnPct: 25, setback: 1}, min(tx, yx), max(tx, yx), yardAt, r.chance(50), fid)
	// Yard props about the farmyard.
	yr := region{min(tx, tx+dir*12) - 1, max(tx, tx+dir*12) + 1, yard - 5, yard + 4}
	for _, tag := range kind.yardProps {
		if x, y, ok := b.spot(r, yr, 1, 1); ok {
			b.place(sheetProp, tag, x, y, prop, r.chance(50), fid)
		}
	}

	for i, e := range kind.enclosures {
		b.enclosure(r.fork(strconv.Itoa(i)), reg, e, fid)
	}
	crops := cropsIn(b.p.Season)
	if kind.crops != nil {
		crops = kind.crops(b.p.Season)
	}
	for i, n := 0, r.between(kind.minFields, kind.maxFields); i < n; i++ {
		w, h := r.between(4, 9), r.between(3, 6)
		x, y, ok := b.spot(r, reg, w, h)
		if !ok {
			continue
		}
		crop := pickOf(r, crops)
		for fy := y; fy < y+h; fy++ {
			for fx := x; fx < x+w; fx++ {
				b.fields[fy*b.w+fx] = crop + 1
				b.setCell(fx, fy, field)
			}
		}
		b.anchor(Anchor{Kind: AnchorField, X: x * TileSize, Y: y * TileSize, Rect: ptr(tileRect(x, y, w, h)), Subject: cropNames[crop], Feature: fid})
		if crop == cropWheat && b.p.Season == Autumn {
			b.edgeProps(r, x, y+h, w, "hay-bale", fid)
		}
		if b.p.Biome == Farmland && r.chance(45) {
			b.hedge(x, y-1, w, fid)
		}
	}
	if kind.orchard != nil {
		w, h := r.between(7, 11), r.between(6, 9)
		if x, y, ok := b.spot(r, reg, w, h); ok {
			for oy := y; oy+2 <= y+h; oy += 3 {
				for ox := x; ox+2 <= x+w; ox += 3 {
					b.tryPlace(sheetTree, pickOf(r, kind.orchard), ox, oy, plant, r.chance(50), fid)
				}
			}
			b.fillCellsIfFree(x, y, w, h, plant)
		}
	}
	if kind.name == "arable" && r.chance(30) {
		f := pickOf(r, []string{faceS, faceE, faceN, faceW})
		if x, y, ok := b.spot(r, reg, 3, 3); ok {
			b.placeBuilding(r, windmill, f, x, y, fid)
		}
	}
}

// enclosure fences a pen and fills it with one herd.
func (b *builder) enclosure(r *rng, reg region, e enclosure, fid int) {
	iw, ih := r.between(e.minW, e.maxW), r.between(e.minH, e.maxH)
	x, y, ok := b.spot(r, reg, iw+2, ih+2)
	if !ok {
		return
	}
	base := fenceWood
	if r.chance(e.herd.wall) {
		base = fenceStone
	}
	gate := x + 1 + r.intn(iw)
	if base == fenceStone {
		gate = -1
	}
	b.fence(x, y, iw+2, ih+2, base, gate)
	b.fillCells(x, y, iw+2, ih+2, pen)
	ix, iy := x+1, y+1
	if e.herd.mud {
		for cy := iy; cy <= iy+ih; cy++ {
			for cx := ix; cx <= ix+iw; cx++ {
				if b.canDirt(cx, cy) {
					b.setCorner(cx, cy, dirt)
				}
			}
		}
	}
	inside := tileRect(ix, iy, iw, ih)
	b.anchor(Anchor{Kind: AnchorPen, X: inside.X, Y: inside.Y, Rect: &inside, Subject: e.herd.species, Feature: fid})

	// Props sit inside, along the top fence.
	for i, tag := range e.props {
		if i < iw {
			b.sprite(Sprite{Asset: sheetProp.asset, Tag: tag, X: (ix+i*2%iw)*TileSize + 8, Y: iy*TileSize + 14, Feature: fid})
		}
	}
	n := e.herd.density * iw * ih / 100
	if b.p.Season == Winter {
		n /= 2
	}
	n = max(e.herd.min, min(n, e.herd.max))
	var placed [][2]int
	for i := 0; i < n; i++ {
		tag := pickOf(r, e.herd.tags)
		if i == 0 && e.herd.leader != "" {
			tag = e.herd.leader
		}
		for range 12 {
			ax := r.between(inside.X+12, inside.X+inside.W-12)
			ay := r.between(inside.Y+TileSize+6, inside.Y+inside.H-2)
			clear := true
			for _, p := range placed {
				if abs(p[0]-ax) < 20 && abs(p[1]-ay) < 12 {
					clear = false
				}
			}
			if clear {
				placed = append(placed, [2]int{ax, ay})
				b.sprite(Sprite{Asset: sheetAnimal.asset, Tag: tag, X: ax, Y: ay, FlipX: r.chance(50), Phase: r.intn(1600), Feature: fid})
				break
			}
		}
	}
}

// hedge plants a hedgerow along tile row y from x for w tiles, where free.
func (b *builder) hedge(x, y, w, fid int) {
	for i := 0; i < w; i++ {
		if b.cell(x+i, y) != free {
			return
		}
	}
	for i := 0; i < w; i++ {
		tag := "hedge"
		switch i {
		case 0:
			tag = "hedge-end-left"
		case w - 1:
			tag = "hedge-end-right"
		}
		b.place(sheetShrub, tag, x+i, y, plant, false, fid)
	}
}

// edgeProps lines a few props along tile row y.
func (b *builder) edgeProps(r *rng, x, y, w int, tag string, fid int) {
	for i := r.intn(2); i < w; i += r.between(2, 3) {
		if b.cell(x+i, y) == free {
			b.place(sheetProp, tag, x+i, y, prop, false, fid)
		}
	}
}

func (b *builder) fillCellsIfFree(x, y, w, h int, c cell) {
	for ty := y; ty < y+h; ty++ {
		for tx := x; tx < x+w; tx++ {
			if b.cell(tx, ty) == free {
				b.setCell(tx, ty, c)
			}
		}
	}
}

func ptr[T any](v T) *T { return &v }
