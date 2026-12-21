package course

import (
	"fmt"
	"strconv"
)

// cabins builds a lone cabin in each cabin zone: a clearing in the trees, a
// woodpile, a path down to the water and perhaps a canoe at a little jetty.
func (b *builder) cabins(r *rng) {
	for _, s := range sides {
		for i, z := range b.zones[s] {
			if z.kind != zoneCabin {
				continue
			}
			cr := r.fork(fmt.Sprintf("%s-%d", s, i))
			edge := b.bankEdge(s, z.x0, z.x1)
			bd := pickOf(cr, logCabins[b.p.Biome])
			// Mostly facing the water, now and then side-on.
			f := faceS
			if s == south {
				f = faceN
			}
			if cr.chance(25) {
				f = pickOf(cr, []string{faceE, faceW})
			}
			fw, fh := bd.kind.footprint(f)
			if z.x1-z.x0 < fw+10 {
				continue
			}
			tx := cr.between(z.x0+3, z.x1-fw-6)
			d := cr.between(3, 6)
			ty := edge + d
			if s == north {
				ty = edge - d - fh + 1
			}
			if !b.rectFree(tx-2, ty-2, fw+4, fh+4) {
				continue
			}
			fid := b.feature(Feature{Kind: "cabin", Side: s.String(), Rect: tileRect(tx-2, ty-2, fw+4, fh+4)})
			b.fillCells(tx-2, ty-2, fw+4, fh+4, reserved)
			b.fillCells(tx, ty, fw, fh, free)
			b.placeBuilding(cr, bd, f, tx, ty, fid)
			// Woodpile and stump by a side wall, away from the door.
			sx := tx - 1
			if f == faceW {
				sx = tx + fw
			}
			for i, tag := range []string{"woodpile", "stump", "log"} {
				if i < 2 || cr.chance(50) {
					y := ty + fh - 1 - i
					if b.cell(sx, y) == reserved {
						b.setCell(sx, y, free)
						b.place(sheetProp, tag, sx, y, prop, cr.chance(50), fid)
					}
				}
			}
			// A path from the door down to the water.
			var cx, cy int
			switch f {
			case faceS:
				cx, cy = tx+fw/2, ty+fh+1
			case faceN:
				cx, cy = tx+fw/2, ty-1
			case faceE:
				cx, cy = tx+fw+1, ty+fh/2
			default:
				cx, cy = tx-1, ty+fh/2
			}
			laid := b.path(cx, cy, cx, b.riverside(s, cx))
			b.pathAnchor(laid, fid)
			if !cr.chance(55) || !b.dock(cr, s, cx, fid, cabinBoats) {
				b.anchor(Anchor{Kind: AnchorFishing, X: cx * TileSize, Y: b.riverside(s, cx) * TileSize, Facing: s.facing(), Feature: fid})
			}
		}
	}
}

// markers puts up a sign on the north bank every 250 m, and marks the
// banks at the start and finish for spectators.
func (b *builder) markers(r *rng) {
	for m := 250; m < b.p.LengthMeters; m += 250 {
		x := (b.startX + m*PixelsPerMeter) / TileSize
		for try := 0; try < 6; try++ {
			tx := x + try/2*sign(try%2*2-1)
			y := b.bankEdge(north, tx, tx+1)
			if b.cell(tx, y) == free {
				px, py := b.place(sheetProp, "signpost", tx, y, prop, false, -1)
				b.anchor(Anchor{Kind: AnchorMarker, X: px, Y: py, Subject: strconv.Itoa(m), Feature: -1})
				break
			}
		}
	}
	for _, s := range sides {
		for _, z := range b.zones[s] {
			if z.kind != zoneCrowd {
				continue
			}
			edge := b.bankEdge(s, z.x0, z.x1)
			depth := 5
			y := edge
			if s == north {
				y = edge - depth + 1
			}
			rect := tileRect(z.x0, y, z.x1-z.x0, depth)
			b.anchor(Anchor{Kind: AnchorSpectators, X: rect.X, Y: rect.Y, Rect: &rect, Facing: s.facing(), Feature: -1})
			b.fillCellsIfFree(z.x0, y, z.x1-z.x0, depth, reserved)
			for x := z.x0 + 2; x < z.x1; x += r.between(6, 9) {
				by := inland(s, edge, depth)
				if b.cell(x, by) == free {
					b.place(sheetProp, "bench", x, by, prop, false, -1)
				}
			}
		}
	}
}

// wild fills the land nobody built on: forest, woods and meadow, and the
// riverside (reeds, lilies, willows, anglers' spots).
func (b *builder) wild(r *rng) {
	trees := forestTrees[b.p.Biome]
	season := b.p.Season
	plantTag := func(r *rng, tags []string) string {
		for range 6 {
			if t := pickOf(r, tags); plantInSeason(t, season) {
				return t
			}
		}
		return "grass-tuft"
	}
	// Riverside first, so the banks get their reeds and willows.
	for x := 0; x < b.w-1; x++ {
		for _, s := range sides {
			z := b.zoneAt(s, x)
			shore := b.shoreTile(s, x)
			if z != zoneCrowd && b.cell(x, shore) == water && b.decor[shore*b.w+x] == 0 && b.above[shore*b.w+x] == 0 && r.chance(14) {
				b.sprite(Sprite{Asset: sheetShrub.asset, Tag: "reeds", X: x*TileSize + 8, Y: shore*TileSize + 14, FlipX: r.chance(50), Feature: -1})
				b.setCell(x, shore, reserved)
			}
			edge := b.bankTile(s, x)
			if (z == zoneMeadow || z == zoneWoods || z == zoneFarm) && r.chance(3) {
				ty := edge
				if s == north {
					ty = edge - 1
				}
				if b.tryPlace(sheetTree, pickOf(r, waterTrees), x, ty, plant, r.chance(50), -1) {
					continue
				}
			}
			if z != zoneCrowd && z != zoneVillage && b.cell(x, edge) == free && r.chance(2) {
				b.anchor(Anchor{Kind: AnchorFishing, X: x*TileSize + 8, Y: edge*TileSize + 12, Facing: s.facing(), Feature: -1})
				b.setCell(x, edge, reserved)
			}
		}
		// Lilies on still water at the edges, never in the corridor.
		if season != Winter {
			ct := min(b.river.corrT[x], b.river.corrT[x+1]) - 1
			cb := max(b.river.corrB[x], b.river.corrB[x+1])
			for y := 0; y < b.h; y++ {
				if y >= ct && y <= cb {
					continue
				}
				if b.cell(x, y) != water || b.decor[y*b.w+x] != 0 || !b.allWater(x, y) {
					continue
				}
				if c := b.corner(x, y); c != shallow && c != mid {
					continue
				}
				if r.chance(3) {
					tag := "lily-pads"
					if season == Summer && r.chance(35) {
						tag = "lily-flower"
					}
					b.sprite(Sprite{Asset: sheetShrub.asset, Tag: tag, X: x*TileSize + 8, Y: y*TileSize + 12, FlipX: r.chance(50), Feature: -1})
					b.setCell(x, y, reserved)
				}
			}
		}
	}

	for y := 0; y < b.h-1; y++ {
		for x := 0; x < b.w; x++ {
			if b.cell(x, y) != free {
				continue
			}
			s := north
			if y > b.river.corrT[x] {
				s = south
			}
			z := b.zoneAt(s, x)
			var treePct, plantPct, rockPct int
			treeTags, plants := trees, woodsUndergrow
			switch z {
			case zoneForest, zoneCabin:
				treePct, plantPct = 40, 10
			case zoneWoods:
				treePct, plantPct, rockPct = 13, 7, 1
			case zoneMeadow:
				treePct, plantPct, rockPct = 1, 9, 1
				treeTags, plants = treeSet{tags: loneTrees}, meadowPlants
			case zoneFarm:
				treePct, plantPct = 1, 3
				treeTags, plants = treeSet{tags: loneTrees}, meadowPlants
			case zoneVillage, zoneHamlet:
				treePct, plantPct = 2, 5
				treeTags, plants = treeSet{tags: gardenTrees}, gardenPlants
			case zoneCrowd:
				plantPct = 3
				plants = []string{"grass-tuft", "tall-grass"}
			}
			roll := int(noise(b.p.Seed, "wild", x, y) % 1000)
			switch {
			case roll < treePct*10:
				tag := pickTree(r, treeTags)
				b.tryPlace(sheetTree, tag, x, y, plant, r.chance(50), -1)
			case roll < (treePct+plantPct)*10:
				b.place(sheetShrub, plantTag(r, plants), x, y, plant, r.chance(50), -1)
			case roll < (treePct+plantPct+rockPct)*10:
				b.place(sheetProp, pickOf(r, rocks), x, y, prop, r.chance(50), -1)
			}
		}
	}
	// An anchor for butterflies and birds every so often over meadow.
	for _, s := range sides {
		last := -24
		for x := 0; x+8 < b.w; x++ {
			if b.zoneAt(s, x) != zoneMeadow || x-last < 24 {
				continue
			}
			last = x
			edge := b.bankTile(s, x)
			y := inland(s, edge, 2)
			if s == north {
				y = inland(s, edge, 7)
			}
			if y < 0 || y+6 > b.h {
				continue
			}
			rect := tileRect(x, y, 8, 6)
			b.anchor(Anchor{Kind: AnchorMeadow, X: rect.X, Y: rect.Y, Rect: &rect, Feature: -1})
		}
	}
}

func pickTree(r *rng, t treeSet) string {
	if t.weights == nil {
		return pickOf(r, t.tags)
	}
	return t.tags[r.pick(t.weights)]
}

// allWater reports whether tile (x, y) is water at every corner.
func (b *builder) allWater(x, y int) bool {
	return b.corner(x, y).water() && b.corner(x+1, y).water() && b.corner(x, y+1).water() && b.corner(x+1, y+1).water()
}
