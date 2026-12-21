package course

import "fmt"

// Bridge types in tiles/bridge: 16 tiles each, the north-south half first.
const (
	bridgeRope = 0
	bridgeFoot = 16
	// Bridges at least ~400 m apart, and well clear of the start and finish.
	bridgeGap      = 200
	bridgeLineGap  = 30
	loneBridgePct  = 12
	alleyBridgePct = 55
)

// crossings puts bridges over the river: some village alleys carry on
// across it, and now and then a lone footpath crosses.
func (b *builder) crossings(r *rng) {
	type candidate struct {
		x       int // corner column the bridge is centred on
		kind    int
		feature int
	}
	var cands []candidate
	for _, a := range b.alleys {
		if !a.docked && r.chance(alleyBridgePct) {
			cands = append(cands, candidate{a.x, bridgeFoot, a.feature})
		}
	}
	for i, z := range b.zones[north] {
		zr := r.fork(fmt.Sprint(i))
		switch z.kind {
		case zoneVillage, zoneHamlet, zoneCrowd:
			continue
		}
		if z.x1-z.x0 < 12 || !zr.chance(loneBridgePct) {
			continue
		}
		kind := bridgeFoot
		if z.kind == zoneForest || z.kind == zoneWoods || b.zoneAt(south, (z.x0+z.x1)/2) == zoneForest {
			kind = bridgeRope
		}
		cands = append(cands, candidate{zr.between(z.x0+4, z.x1-4), kind, -1})
	}
	// Earlier candidates win: alleys first, then lone bridges west to east.
	var built []int
	for _, c := range cands {
		if abs(c.x*TileSize-b.startX) < bridgeLineGap*TileSize || abs(c.x*TileSize-b.finishX) < bridgeLineGap*TileSize {
			continue
		}
		ok := c.x > 2 && c.x < b.w-2
		for _, x := range built {
			if abs(x-c.x) < bridgeGap {
				ok = false
			}
		}
		if ok && b.bridge(r, c.x, c.kind, c.feature) {
			built = append(built, c.x)
		}
	}
}

// bridge lays a north-south bridge on tile columns x-1 and x, from solid
// ground on one bank to solid ground on the other, and leads paths away
// from both ends.
func (b *builder) bridge(r *rng, x, kind, feature int) bool {
	yn := b.bankEdge(north, x-1, x+1)
	ys := b.bankEdge(south, x-1, x+1)
	for y := yn; y <= ys; y++ {
		for _, tx := range []int{x - 1, x} {
			if b.above[y*b.w+tx] != 0 || b.decor[y*b.w+tx] != 0 {
				return false
			}
			if c := b.cell(tx, y); y == yn || y == ys {
				if c != free && c != path && c != reserved {
					return false
				}
			}
		}
	}
	alt := 0
	for y := yn; y <= ys; y++ {
		id := 2 // middles; each row is a left tile then a right one
		switch {
		case y == yn:
			id = 0
		case y == ys:
			id = 6
		case y-yn > 1 && ys-y > 1:
			alt++
			if (kind == bridgeFoot && alt%4 == 0) || (kind == bridgeRope && r.chance(4)) {
				id = 4
			}
		}
		for i, tx := range []int{x - 1, x} {
			b.above[y*b.w+tx] = gid(tsBridge, kind+id+i)
			if b.cell(tx, y) == free {
				b.setCell(tx, y, reserved)
			}
		}
	}
	name := "footbridge"
	if kind == bridgeRope {
		name = "rope-bridge"
	}
	fid := feature
	if fid < 0 {
		fid = b.feature(Feature{Kind: name, Side: "both", Rect: tileRect(x-1, yn, 2, ys-yn+1)})
	}
	// Paths lead away from both ends.
	pn := b.path(x, yn, x, yn-r.between(5, 10))
	ps := b.path(x, ys+1, x, ys+1+r.between(5, 10))
	walk := [][2]int{{x * TileSize, yn * TileSize}, {x * TileSize, (ys + 1) * TileSize}}
	if len(pn) > 0 {
		walk[0] = [2]int{x * TileSize, pn[len(pn)-1][1] * TileSize}
	}
	if len(ps) > 0 {
		walk[1] = [2]int{x * TileSize, ps[len(ps)-1][1] * TileSize}
	}
	b.anchor(Anchor{Kind: AnchorPath, X: walk[0][0], Y: walk[0][1], Points: walk, Subject: name, Feature: fid})
	// Anglers like bridges.
	if r.chance(50) {
		mid := (yn + ys + 1) * TileSize / 2
		b.anchor(Anchor{Kind: AnchorFishing, X: x*TileSize + TileSize - 2, Y: mid, Facing: "e", Subject: name, Feature: fid})
	}
	return true
}
