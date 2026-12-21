package course

// river is the water's shape, one value per corner column (w+1 of them), all
// in corner rows. Corners waterN..waterS (inclusive) are water; the racing
// corridor is corners corrT..corrB, so tile rows corrT..corrB-1 are open
// water on every column.
type river struct {
	corrT, corrB   []int
	waterN, waterS []int
}

// River shape limits, in tiles.
const (
	padTiles      = 1  // open water between the outer lanes and the corridor edge
	meanderMax    = 10 // how far the corridor swings from the middle
	marginMin     = 2  // water between corridor and bank, at least
	marginMax     = 16 // ... and at most, in a wide bay
	jitterMax     = 1  // small wobbles in a bank
	landTiles     = 16 // land on each side beyond the widest water
	straightTiles = 16 // the corridor runs straight this far either side of the start and finish
)

// corridorTiles is the corridor's height in tiles for a number of lanes.
func corridorTiles(lanes int) int {
	return (lanes*LaneWidth+TileSize-1)/TileSize + 2*padTiles
}

// mapHeight is the map's height in tiles for a number of lanes.
func mapHeight(lanes int) int {
	return corridorTiles(lanes) + 2*(meanderMax+marginMax+jitterMax+landTiles)
}

// wander is a smooth random walk in sixteenths: it eases toward a target
// at most maxVel per column, and when it gets there it may hold still for a
// while before picking the next one. Its whole value never moves more than
// one per column while maxVel <= 16.
type wander struct {
	pos, vel, target int
	maxVel           int
	hold             int
	next             func(r *rng) (target, hold int)
}

func newWander(r *rng, start, maxVel int, next func(r *rng) (int, int)) *wander {
	w := &wander{pos: start * 16, maxVel: maxVel, next: next}
	t, _ := next(r)
	w.target = t * 16
	return w
}

// step advances one column. With stop set it eases to a halt and stays.
func (w *wander) step(r *rng, stop bool) {
	if stop {
		w.target, w.hold = w.pos, 0
	}
	if w.hold > 0 {
		w.hold--
		return
	}
	d := w.target - w.pos
	if !stop && abs(d) < 8 && abs(w.vel) <= 1 {
		t, h := w.next(r)
		w.target, w.hold, w.vel = t*16, h, 0
		return
	}
	// Speed toward the target, slowing as it nears; change speed by at most
	// one sixteenth per column, so bends are curves, not corners.
	want := max(-w.maxVel, min(d/6, w.maxVel))
	if abs(d) < 8 {
		want = 0
	}
	w.vel += sign(want - w.vel)
	w.pos += w.vel
}

// value is the walk's position, rounded to a whole corner.
func (w *wander) value() int { return (w.pos + 8) >> 4 }

// makeRiver shapes the river and writes its corner levels.
func (b *builder) makeRiver(r *rng) {
	n := b.w + 1
	ct := corridorTiles(b.p.Lanes)
	mid0 := (b.h - ct) / 2
	rv := river{
		corrT: make([]int, n), corrB: make([]int, n),
		waterN: make([]int, n), waterS: make([]int, n),
	}

	// The corridor meanders at up to half a tile per column, and runs
	// straight past the start and finish lines, like a real course.
	centre := newWander(r.fork("centre"), 0, 8, func(r *rng) (int, int) {
		return r.between(-meanderMax, meanderMax), r.between(0, 20)
	})
	// Each bank keeps its own distance from the corridor: mostly a few
	// tiles, sometimes wider, now and then a broad bay. One bank can widen
	// while the other holds still.
	bank := func(label string) *wander {
		return newWander(r.fork(label), r.between(marginMin, 5), 16, func(r *rng) (int, int) {
			hold := r.between(0, 24)
			switch {
			case r.chance(15):
				return r.between(11, marginMax), r.between(0, 12) // a bay
			case r.chance(35):
				return r.between(6, 10), hold
			}
			return r.between(marginMin, 5), hold
		})
	}
	bankN, bankS := bank("north"), bank("south")
	jitter := r.fork("jitter")
	jN, jS := 0, 0
	startCol, finishCol := b.startX/TileSize, b.finishX/TileSize
	near := func(x, d int) bool { return abs(x-startCol) < d || abs(x-finishCol) < d }

	for x := 0; x < n; x++ {
		if x > 0 {
			centre.step(r, near(x, straightTiles+12))
			bankN.step(r, false)
			bankS.step(r, false)
			// Small wobbles, so a bank isn't a ruler line.
			if jitter.chance(10) {
				jN = max(-jitterMax, min(jN+jitter.between(-1, 1), jitterMax))
			}
			if jitter.chance(10) {
				jS = max(-jitterMax, min(jS+jitter.between(-1, 1), jitterMax))
			}
		}
		rv.corrT[x] = mid0 + centre.value()
		rv.corrB[x] = rv.corrT[x] + ct
		rv.waterN[x] = rv.corrT[x] - max(marginMin, bankN.value()+jN)
		rv.waterS[x] = rv.corrB[x] + max(marginMin, bankS.value()+jS)
	}
	b.river = rv

	// Depth. The land edge is jagged, but the water's own bands are not:
	// the shallows end along a gently smoothed line, and deep water begins
	// along a much smoother one, each with its own slowly changing inset,
	// so the bands drift independently of each other and of the bank.
	// Bays are shallow.
	depth := r.fork("depth")
	band := func(edge []int, dir int, label string) (shoal, deepEdge []int) {
		sr := depth.fork(label)
		shW := newWander(sr.fork("shallow"), 3, 3, func(r *rng) (int, int) { return r.between(2, 5), r.between(10, 60) })
		pad := newWander(sr.fork("deep"), 4, 2, func(r *rng) (int, int) { return r.between(2, 7), r.between(20, 80) })
		shoalT := smooth(edge, 5)
		deepT := smooth(edge, 14)
		shoal, deepEdge = make([]int, n), make([]int, n)
		for x := 0; x < n; x++ {
			if x > 0 {
				shW.step(sr, false)
				pad.step(sr, false)
			}
			margin := abs(edge[x] - rv.corrT[x])
			if dir < 0 {
				margin = abs(edge[x] - rv.corrB[x])
			}
			bay := max(0, margin-7) * 16 / 2
			shoal[x] = shoalT[x] + dir*(shW.pos+bay)
			deepEdge[x] = deepT[x] + dir*(shW.pos+bay+pad.pos)
		}
		return settle(shoal, edge, dir, 2), settle(deepEdge, nil, dir, 0)
	}
	shN, deepN := band(rv.waterN, 1, "north")
	shS, deepS := band(rv.waterS, -1, "south")
	// Deep water, at least two rows wide and kept two rows off the shallows.
	// Pools taper at their ends, a row a column, instead of stopping square.
	dn, ds := make([]int, n), make([]int, n)
	for x := 0; x < n; x++ {
		dn[x], ds[x] = max(deepN[x], shN[x]+2), min(deepS[x], shS[x]-2)
	}
	taper := func(x, prev int) {
		w := ds[x] - dn[x] + 1
		if w < 2 {
			ds[x] = dn[x] - 1 // none
			return
		}
		pw := 0
		if prev >= 0 && prev < n {
			pw = max(0, ds[prev]-dn[prev]+1)
		}
		if lim := max(2, pw+1); w > lim {
			c := (dn[x] + ds[x]) / 2
			dn[x] = c - (lim-1)/2
			ds[x] = dn[x] + lim - 1
		}
	}
	for x := 0; x < n; x++ {
		taper(x, x-1)
	}
	for x := n - 1; x >= 0; x-- {
		taper(x, x+1)
	}
	// A pool shorter than a few tiles is a speck: fill it in.
	for x := 0; x < n; {
		if ds[x] < dn[x] {
			x++
			continue
		}
		end := x
		for end < n && ds[end] >= dn[end] {
			end++
		}
		if end-x < 8 {
			for i := x; i < end; i++ {
				ds[i] = dn[i] - 1
			}
		}
		x = end
	}
	for x := 0; x < n; x++ {
		for y := rv.waterN[x]; y <= rv.waterS[x]; y++ {
			l := mid
			switch {
			case y < shN[x] || y > shS[x]:
				l = shallow
			case y >= dn[x] && y <= ds[x]:
				l = deep
			}
			b.setCorner(x, y, l)
		}
	}
	b.smoothWater()

	// Tiles with any water corner are water.
	for y := 0; y < b.h; y++ {
		for x := 0; x < b.w; x++ {
			if b.corner(x, y).water() || b.corner(x+1, y).water() || b.corner(x, y+1).water() || b.corner(x+1, y+1).water() {
				b.setCell(x, y, water)
			}
		}
	}
}

// smoothWater makes every tile drawable: a tile can only hold two terrain
// levels that meet in the art. Where the banks turn sharply a tile can end
// up with land and mid water, or shallow and deep; those corners are raised
// to the level between, until nothing changes. Raising only ever makes
// water shallower, so the corridor stays water.
func (b *builder) smoothWater() {
	for changed := true; changed; {
		changed = false
		for y := 0; y < b.h; y++ {
			for x := 0; x < b.w; x++ {
				var land, shal, midw, deepw bool
				for _, c := range [4][2]int{{x, y}, {x + 1, y}, {x, y + 1}, {x + 1, y + 1}} {
					switch b.corner(c[0], c[1]) {
					case deep:
						deepw = true
					case mid:
						midw = true
					case shallow:
						shal = true
					default:
						land = true
					}
				}
				var from, to level
				switch {
				case land && (midw || deepw):
					from, to = mid, shallow
					if !midw {
						from = deep
					}
				case deepw && (shal || land):
					from, to = deep, mid
				default:
					continue
				}
				for _, c := range [4][2]int{{x, y}, {x + 1, y}, {x, y + 1}, {x + 1, y + 1}} {
					if l := b.corner(c[0], c[1]); l == from || (to == shallow && l == deep) {
						b.setCorner(c[0], c[1], to)
						changed = true
					}
				}
			}
		}
	}
}

// smooth is a moving average of v over 2*r+1 columns, in sixteenths.
func smooth(v []int, r int) []int {
	out := make([]int, len(v))
	sum := 0
	at := func(i int) int { return v[max(0, min(i, len(v)-1))] }
	for i := -r; i <= r; i++ {
		sum += at(i)
	}
	for i := range v {
		out[i] = sum * 16 / (2*r + 1)
		sum += at(i+r+1) - at(i-r)
	}
	return out
}

// settle turns a line in sixteenths into whole corner rows that never
// wobble: the row moves one step at most per column, and only once the
// line is three quarters of a row away. With an edge, it keeps at least
// gap rows of water between the line and the edge (dir is the way inward).
func settle(line, edge []int, dir, gap int) []int {
	out := make([]int, len(line))
	cur := (line[0] + 8) >> 4
	for i, t := range line {
		switch {
		case t > cur*16+12:
			cur++
		case t < cur*16-12:
			cur--
		}
		if edge != nil {
			if dir > 0 && cur < edge[i]+gap {
				cur = edge[i] + gap
			}
			if dir < 0 && cur > edge[i]-gap {
				cur = edge[i] - gap
			}
		}
		out[i] = cur
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// bankTile is the land tile row nearest the water on side s at tile column
// x: the last tile with no water corner.
func (b *builder) bankTile(s side, x int) int {
	if s == north {
		return min(b.river.waterN[x], b.river.waterN[x+1]) - 2
	}
	return max(b.river.waterS[x], b.river.waterS[x+1]) + 1
}

// shoreTile is the first tile of side s's bank that has water in it.
func (b *builder) shoreTile(s side, x int) int {
	if s == north {
		return b.bankTile(s, x) + 1
	}
	return b.bankTile(s, x) - 1
}

// bankEdge is the land tile row nearest the water over columns x0..x1-1:
// features on side s at or beyond it (inland) are clear of the water on
// every column.
func (b *builder) bankEdge(s side, x0, x1 int) int {
	x0, x1 = max(0, x0), min(b.w, max(x1, x0+1))
	e := b.bankTile(s, x0)
	for x := x0 + 1; x < x1; x++ {
		if s == north {
			e = min(e, b.bankTile(s, x))
		} else {
			e = max(e, b.bankTile(s, x))
		}
	}
	return e
}

// riverside is the corner row of a path hugging side s's bank around
// corner column x: as near the water as dirt can go.
func (b *builder) riverside(s side, x int) int {
	e := b.bankEdge(s, x-2, x+2)
	if s == north {
		return e
	}
	return e + 1
}

// inland moves n rows from y away from the river on side s.
func inland(s side, y, n int) int {
	if s == north {
		return y - n
	}
	return y + n
}

// landWidth is how many tiles of land side s has from edge to the map edge.
func (b *builder) landWidth(s side, edge int) int {
	if s == north {
		return edge + 1
	}
	return b.h - edge
}
