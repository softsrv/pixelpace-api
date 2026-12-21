package course

import "fmt"

// alley is a village path from the riverside path inland, along corner
// column x. Bridges continue alleys over the river.
type alley struct {
	s       side
	x       int
	y0, y1  int // corner rows: riverside end, inland end
	feature int
	docked  bool
}

// settlements builds every village and hamlet zone.
func (b *builder) settlements(r *rng) {
	used := map[string]bool{}
	for _, s := range sides {
		for i, z := range b.zones[s] {
			if z.kind != zoneVillage && z.kind != zoneHamlet {
				continue
			}
			b.settlement(r.fork(fmt.Sprintf("%s-%d", s, i)), s, z, used)
		}
	}
}

func (b *builder) villageName(r *rng, used map[string]bool) string {
	for range 20 {
		n := pickOf(r, namePrefixes) + pickOf(r, nameSuffixes)
		if !used[n] {
			used[n] = true
			return n
		}
	}
	return pickOf(r, namePrefixes) + pickOf(r, nameSuffixes)
}

// Village layout, in tiles.
const (
	mainStreetMin = 9 // from the riverside path to the main street, inland
	mainStreetMax = 11
	laneGap       = 8 // at least this far between cross lanes
)

// settlement lays out a village or hamlet as a little network of paths with
// buildings facing them. A riverside path follows the bank. A village has a
// main street a little inland that wanders as it goes, cross lanes from the
// river up to it (some running on inland as dead ends or turning into back
// lanes), and often a green with a well and a chapel. A hamlet is a few
// houses along the riverside and one lane. Buildings face whichever path
// they front, so the views mix fronts, backs and gable ends.
func (b *builder) settlement(r *rng, s side, z zone, used map[string]bool) {
	village := z.kind == zoneVillage
	x0, x1 := z.x0+2, z.x1-2
	edge := b.bankEdge(s, z.x0, z.x1)
	if b.landWidth(s, edge) < 24 || x1-x0 < 12 {
		return
	}
	fid := b.feature(Feature{Kind: string(z.kind), Name: b.villageName(r, used), Side: s.String()})

	// Choose a building style for the place, mostly kept to.
	weights := make([]int, len(buildingStyles))
	for i, st := range buildingStyles {
		weights[i] = st.weight[b.p.Biome]
	}
	style := buildingStyles[r.pick(weights)]
	pickHouse := func() building {
		switch {
		case r.chance(12):
			return pickOf(r, allCottages)
		case !village || r.chance(40):
			if r.chance(85) {
				return pickOf(r, style.cottages)
			}
			return pickOf(r, allCottages)
		case r.chance(85):
			return pickOf(r, style.houses)
		}
		return pickOf(r, allHouses)
	}
	limit := r.between(3, 6) // a hamlet's houses
	if village {
		limit = 1000
	}
	built := 0
	houses := func() (building, bool) {
		if built >= limit {
			return building{}, false
		}
		built++
		return pickHouse(), true
	}
	street := frontage{next: houses, gapPct: 15, endOnPct: 12, setback: 1}

	// The riverside path runs the length of the place, along the bank.
	riverY := func(x int) int { return b.riverside(s, x) }
	b.pathAnchor(b.pathAlong(x0, x1, riverY), fid)
	far := riverY(x0) // the riverside path's most inland corner row
	for x := x0; x <= x1; x++ {
		if s == north {
			far = min(far, riverY(x))
		} else {
			far = max(far, riverY(x))
		}
	}
	inlandSide := s == north // buildings inland of an east-west path are on its north side

	// The main street, wandering a row or so either way.
	var mainY []int
	mx0, mx1 := x0+r.between(1, 5), x1-r.between(1, 5)
	if village {
		base := inland(s, far, r.between(mainStreetMin, mainStreetMax))
		mainY = make([]int, b.w+1)
		wob := 0
		for x := range mainY {
			if x > mx0 && r.chance(12) {
				wob = max(-1, min(wob+r.between(-1, 1), 1))
			}
			mainY[x] = base + wob
		}
		b.pathAnchor(b.pathAlong(mx0, mx1, func(x int) int { return mainY[x] }), fid)
	}

	// Cross lanes from the river inland, before anything is built.
	nLanes := 1
	if village {
		nLanes = r.between(2, 3)
	}
	type lane struct {
		x, y0, y1 int
		dead      bool // runs on past the main street
	}
	var lanes []lane
	for i := 0; i < nLanes; i++ {
		ax := mx0 + (mx1-mx0)*(i+1)/(nLanes+1) + r.between(-3, 3)
		if len(lanes) > 0 && ax-lanes[len(lanes)-1].x < laneGap {
			continue
		}
		end := inland(s, far, r.between(6, 9))
		dead := false
		if village {
			end = mainY[ax]
			if r.chance(45) {
				end, dead = inland(s, end, r.between(5, 9)), true
			}
		}
		laid := b.path(ax, riverY(ax), ax, end)
		b.pathAnchor(laid, fid)
		if len(laid) > 1 {
			lanes = append(lanes, lane{ax, riverY(ax), laid[len(laid)-1][1], dead})
			b.alleys = append(b.alleys, alley{s: s, x: ax, y0: riverY(ax), y1: laid[len(laid)-1][1], feature: fid})
		}
	}
	alleys := b.alleys[len(b.alleys)-len(lanes):]

	// A back lane turns off the end of a dead-end lane.
	type back struct{ x0, x1, y int }
	var backs []back
	for _, l := range lanes {
		if !l.dead || !r.chance(50) {
			continue
		}
		bx := l.x + r.between(6, 10)
		if r.chance(50) {
			bx = l.x - r.between(6, 10)
		}
		laid := b.path(l.x, l.y1, bx, l.y1)
		b.pathAnchor(laid, fid)
		if len(laid) > 1 {
			backs = append(backs, back{min(l.x, bx), max(l.x, bx), l.y1})
		}
	}

	// A green where a lane meets the main street, with a well, benches and
	// a shade tree, and the chapel looking onto it.
	if village && r.chance(70) && len(lanes) > 0 {
		l := lanes[r.intn(len(lanes))]
		if !l.dead {
			gw, gh := r.between(5, 7), r.between(3, 4)
			gx := l.x - gw/2
			gy := mainY[l.x] + 1 // south of the street
			if inlandSide {
				gy = mainY[l.x] - 1 - gh
			}
			if b.rectFree(gx, gy, gw, gh) {
				b.fillCells(gx, gy, gw, gh, reserved)
				rect := tileRect(gx, gy, gw, gh)
				b.anchor(Anchor{Kind: AnchorLoiter, X: rect.X, Y: rect.Y, Rect: &rect, Subject: "green", Feature: fid})
				wx, wy := gx+gw/2, gy+gh/2
				b.setCell(wx, wy, free)
				x, y := b.place(sheetProp, "well", wx, wy, prop, false, fid)
				b.anchor(Anchor{Kind: AnchorLoiter, X: x, Y: y + 4, Subject: "well", Feature: fid})
				for _, bx := range []int{gx, gx + gw - 1} {
					by := gy + r.intn(gh)
					b.setCell(bx, by, free)
					b.place(sheetProp, "bench", bx, by, prop, bx != gx, fid)
				}
				if r.chance(60) {
					b.fillCells(gx+gw-2, gy, 2, 2, free)
					b.tryPlace(sheetTree, pickOf(r, []string{"linden", "oak-1", "chestnut", "elm"}), gx+gw-2, gy, plant, false, fid)
				}
				// The chapel stands on the far side of the green, facing it.
				cw, ch := chapel.kind.footprint(faceS)
				cx := gx + (gw-cw)/2
				if inlandSide {
					b.placeBuilding(r, chapel, faceS, cx, gy-ch-1, fid)
				} else {
					b.placeBuilding(r, chapel, faceN, cx, gy+gh+1, fid)
				}
			}
		}
	}

	// Buildings along every path: the main street first, then the lanes,
	// the riverside and the back lanes.
	if village {
		mainAt := func(x int) int { return mainY[x] }
		b.alongRow(r, street, mx0, mx1, mainAt, true, fid)
		b.alongRow(r, street, mx0, mx1, mainAt, false, fid)
	}
	for _, l := range lanes {
		b.alongColumn(r, street, l.y0, l.y1, l.x, true, fid)
		b.alongColumn(r, street, l.y0, l.y1, l.x, false, fid)
	}
	riverside := street
	riverside.gapPct = 30
	b.alongRow(r, riverside, x0, x1, riverY, inlandSide, fid)
	for _, bk := range backs {
		b.alongRow(r, street, bk.x0, bk.x1, func(int) int { return bk.y }, true, fid)
		b.alongRow(r, street, bk.x0, bk.x1, func(int) int { return bk.y }, false, fid)
	}
	if village && r.chance(35) && len(lanes) > 0 {
		// A windmill out at the end of a lane, catching the wind.
		l := lanes[r.intn(len(lanes))]
		ww, wh := windmill.kind.footprint(faceS)
		ty := inland(s, l.y1, 1)
		if inlandSide {
			ty = l.y1 - 1 - wh
		}
		b.placeBuilding(r, windmill, pickOf(r, []string{faceS, faceE, faceN, faceW}), l.x-ww/2, ty, fid)
	}

	// Docks at the river ends of the lanes.
	for i, a := range alleys {
		if r.chance(70) {
			alleys[i].docked = b.dock(r, s, a.x, fid, mooredBoats)
		}
	}
	if len(alleys) == 0 && r.chance(70) {
		b.dock(r, s, (x0+x1)/2, fid, mooredBoats)
	}
	// Lamps along the riverside path, on its land side.
	for x := x0 + 1; x < x1; x += r.between(5, 7) {
		ly := riverY(x) - 2
		if s == south {
			ly = riverY(x) + 1
		}
		if b.cell(x, ly) == free {
			b.place(sheetProp, "lamp", x, ly, prop, false, fid)
		}
	}
	depth := 10
	if village {
		depth = mainStreetMax + 12
	}
	ya, yb := edge, inland(s, edge, depth)
	b.features[fid].Rect = tileRect(x0, min(ya, yb), x1-x0+1, abs(yb-ya)+1)
}

// dock builds a pier out from side s's bank down tile column x, with a boat
// tied up beside it, and returns whether it fit.
func (b *builder) dock(r *rng, s side, x, feature int, boats []string) bool {
	if x < 1 || x >= b.w-2 {
		return false
	}
	shore := b.shoreTile(s, x)
	// The pier stops a tile short of the racing corridor, on its own column
	// and the boat's.
	var far int
	if s == north {
		far = min(b.river.corrT[x], b.river.corrT[x+1], b.river.corrT[x+2]) - 2
		far = min(far, shore+r.between(2, 4))
	} else {
		far = max(b.river.corrB[x], b.river.corrB[x+1], b.river.corrB[x+2]) + 1
		far = max(far, shore-r.between(2, 4))
	}
	if (s == north && far-shore < 2) || (s == south && shore-far < 2) {
		return false
	}
	y0, y1 := min(shore, far), max(shore, far)
	for y := y0; y <= y1; y++ {
		for _, cx := range []int{x, x + 1} {
			if b.decor[y*b.w+cx] != 0 || b.above[y*b.w+cx] != 0 {
				return false
			}
		}
	}
	for y := y0; y <= y1; y++ {
		id := 0
		switch y {
		case y0:
			id = 1
		case y1:
			id = 2
		}
		b.decor[y*b.w+x] = gid(tsDock, id)
		b.setCell(x, y, reserved)
	}
	end, land := y1, y0
	if s == south {
		end, land = y0, y1
	}
	b.anchor(Anchor{Kind: AnchorFishing, X: x*TileSize + TileSize/2, Y: end*TileSize + 8, Facing: s.facing(), Feature: feature})
	if r.chance(50) {
		b.sprite(Sprite{Asset: sheetProp.asset, Tag: pickOf(r, dockProps), X: x*TileSize + TileSize/2, Y: land*TileSize + 14, Feature: feature})
	}
	if r.chance(80) {
		// Tied alongside the east side of the pier, pointing along it, a
		// few px of water between hull and planks.
		bx := (x+1)*TileSize + 6
		by := (y0+y1+1)*TileSize/2 + 2
		tag := pickOf(r, boats) + "-" + pickOf(r, []string{"n", "s"})
		b.sprite(Sprite{Asset: sheetBoat.asset, Tag: tag + "-bob", X: bx, Y: by, Phase: r.intn(1600), Feature: feature})
		b.anchor(Anchor{Kind: AnchorMooring, X: bx, Y: by, Subject: tag, Feature: feature})
		for y := y0; y <= y1; y++ {
			b.setCell(x+1, y, reserved)
		}
	}
	return true
}
