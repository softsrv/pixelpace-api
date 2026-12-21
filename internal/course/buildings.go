package course

// placeBuilding puts bd facing f with its footprint's top-left tile at
// (tx, ty), with a door anchor on the side it faces and perhaps a smoking
// chimney. It reports false, placing nothing, if the ground isn't free.
func (b *builder) placeBuilding(r *rng, bd building, f string, tx, ty, feature int) bool {
	fw, fh := bd.kind.footprint(f)
	if !b.rectFree(tx, ty, fw, fh) {
		return false
	}
	s := bd.kind.sheet
	left := tx*TileSize + (fw*TileSize-s.w)/2
	top := (ty+fh)*TileSize - s.h
	x, y := left+s.pivotX, top+s.pivotY
	b.sprite(Sprite{Asset: s.asset, Tag: bd.tag + "-" + f, X: x, Y: y, Feature: feature})
	b.fillCells(tx, ty, fw, fh, structure)

	door := Anchor{Kind: AnchorDoor, X: x, Y: (ty+fh)*TileSize + 2, Facing: f, Feature: feature}
	switch f {
	case faceN:
		door.Y = ty*TileSize - 2
	case faceE:
		door.X, door.Y = (tx+fw)*TileSize+2, ty*TileSize+fh*TileSize/2
	case faceW:
		door.X, door.Y = tx*TileSize-2, ty*TileSize+fh*TileSize/2
	}
	b.anchor(door)
	if c, ok := bd.kind.chimney[f]; ok && r.chance(65) {
		b.anchor(Anchor{Kind: AnchorChimney, X: x + c[0], Y: y - c[1], Feature: feature})
	}
	return true
}

// frontage lines one side of a path with buildings facing it, like the
// houses along a village street: each set back from the path by 0-1 tiles
// and spaced 0-2 apart, now and then gable-end on, with gaps for gardens.
type frontage struct {
	next     func() (building, bool) // the next building; false to stop
	gapPct   int                     // chance of a garden instead of a building
	endOnPct int                     // chance a building turns its end to the path
	setback  int                     // most tiles a building stands back
}

// alongRow lines the path along corner columns x0..x1, at corner row y(x),
// on its north side (buildings face s) or south side (face n).
func (b *builder) alongRow(r *rng, fr frontage, x0, x1 int, y func(x int) int, northSide bool, feature int) {
	face := faceS
	if !northSide {
		face = faceN
	}
	for cursor := x0 + 1; cursor < x1; {
		if r.chance(fr.gapPct) {
			cursor += r.between(2, 3)
			continue
		}
		bd, ok := fr.next()
		if !ok {
			return
		}
		f := face
		if r.chance(fr.endOnPct) {
			f = pickOf(r, []string{faceE, faceW})
		}
		fw, fh := bd.kind.footprint(f)
		if cursor+fw > x1 {
			return
		}
		// Clear of the path all along the frontage.
		py := y(cursor)
		for x := cursor + 1; x <= cursor+fw; x++ {
			if northSide {
				py = min(py, y(x))
			} else {
				py = max(py, y(x))
			}
		}
		back := r.between(0, fr.setback)
		ty := py - 1 - fh - back
		if !northSide {
			ty = py + 1 + back
		}
		if b.placeBuilding(r, bd, f, cursor, ty, feature) {
			cursor += fw + r.between(0, 2)
		} else {
			cursor++
		}
	}
}

// alongColumn lines the path along corner column x, rows y0..y1, on its
// east side (buildings face w) or west side (face e).
func (b *builder) alongColumn(r *rng, fr frontage, y0, y1, x int, eastSide bool, feature int) {
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	face := faceW
	if !eastSide {
		face = faceE
	}
	for cursor := y0 + 1; cursor < y1; {
		if r.chance(fr.gapPct) {
			cursor += r.between(2, 3)
			continue
		}
		bd, ok := fr.next()
		if !ok {
			return
		}
		fw, fh := bd.kind.footprint(face)
		if cursor+fh > y1 {
			return
		}
		back := r.between(0, fr.setback)
		tx := x + 1 + back
		if !eastSide {
			tx = x - 1 - fw - back
		}
		if b.placeBuilding(r, bd, face, tx, cursor, feature) {
			cursor += fh + r.between(1, 2)
		} else {
			cursor++
		}
	}
}
