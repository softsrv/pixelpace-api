package course

// zoneKind is what a stretch of one bank is.
type zoneKind string

const (
	zoneMeadow  zoneKind = "meadow"
	zoneWoods   zoneKind = "woods"
	zoneForest  zoneKind = "forest"
	zoneFarm    zoneKind = "farm"
	zoneVillage zoneKind = "village"
	zoneHamlet  zoneKind = "hamlet"
	zoneCabin   zoneKind = "cabin"
	// zoneCrowd is open bank by the start and finish, kept for spectators.
	zoneCrowd zoneKind = "crowd"
)

func (k zoneKind) wild() bool {
	return k == zoneMeadow || k == zoneWoods || k == zoneForest
}

// zone is tile columns x0..x1-1 of one bank.
type zone struct {
	kind   zoneKind
	x0, x1 int
}

type zoneRule struct {
	kind     zoneKind
	weight   map[Biome]int
	min, max int // length in tiles
}

var zoneRules = []zoneRule{
	{zoneMeadow, map[Biome]int{Farmland: 20, Woodland: 8, Mixed: 16}, 12, 50},
	{zoneWoods, map[Biome]int{Farmland: 10, Woodland: 22, Mixed: 18}, 16, 60},
	{zoneForest, map[Biome]int{Farmland: 3, Woodland: 34, Mixed: 14}, 24, 90},
	{zoneFarm, map[Biome]int{Farmland: 36, Woodland: 6, Mixed: 22}, 26, 44},
	{zoneVillage, map[Biome]int{Farmland: 7, Woodland: 2, Mixed: 5}, 40, 60},
	{zoneHamlet, map[Biome]int{Farmland: 9, Woodland: 9, Mixed: 9}, 22, 32},
	{zoneCabin, map[Biome]int{Farmland: 2, Woodland: 10, Mixed: 6}, 14, 20},
}

// Settlement spacing, in tiles: villages at least ~600 m apart along the
// river (either bank), hamlets ~200 m.
const (
	villageGap = 300
	hamletGap  = 100
	crowdTiles = 20
)

// makeZones splits each bank into zones, from the west end of the map.
func (b *builder) makeZones(r *rng) {
	startCol, finishCol := b.startX/TileSize, b.finishX/TileSize
	lastVillage, lastHamlet := -villageGap, -hamletGap
	// Both banks are laid out together, a zone at a time on whichever bank
	// is shorter, so spacing rules see the settlements on both.
	xs := [2]int{0, 0}
	var prev [2]zoneKind
	var wildRun [2]int
	maxWild := 3
	if b.p.Biome == Woodland {
		maxWild = 6
	}
	for xs[north] < b.w || xs[south] < b.w {
		s := north
		if xs[south] < xs[north] {
			s = south
		}
		x := xs[s]
		var z zone
		switch {
		case x < startCol-crowdTiles:
			z = zone{zoneMeadow, x, startCol - crowdTiles}
		case x < startCol+crowdTiles:
			z = zone{zoneCrowd, x, startCol + crowdTiles}
		case x >= finishCol-crowdTiles && x < finishCol+crowdTiles:
			z = zone{zoneCrowd, x, finishCol + crowdTiles}
		case x >= finishCol+crowdTiles:
			z = zone{zoneMeadow, x, b.w}
		default:
			weights := make([]int, len(zoneRules))
			for i, rule := range zoneRules {
				weights[i] = rule.weight[b.p.Biome]
				switch {
				case rule.kind == prev[s] && rule.kind != zoneForest && rule.kind != zoneWoods:
					weights[i] = 0 // no two farms or villages in a row
				case rule.kind == zoneVillage && x-lastVillage < villageGap:
					weights[i] = 0
				case (rule.kind == zoneHamlet || rule.kind == zoneVillage) && x-lastHamlet < hamletGap:
					weights[i] = 0
				case wildRun[s] >= maxWild && rule.kind.wild():
					weights[i] = 0 // a long stretch of nothing: time for a farm
				}
			}
			i := r.pick(weights)
			if i < 0 {
				i = 0 // meadow
			}
			rule := zoneRules[i]
			z = zone{rule.kind, x, x + r.between(rule.min, rule.max)}
			// Don't run into the crowd at the finish line.
			if z.x1 > finishCol-crowdTiles {
				z.x1 = finishCol - crowdTiles
			}
			if z.x1-z.x0 < rule.min && !rule.kind.wild() {
				z.kind = zoneMeadow
			}
			switch z.kind {
			case zoneVillage:
				lastVillage, lastHamlet = x, x
			case zoneHamlet:
				lastHamlet = x
			}
		}
		z.x1 = min(z.x1, b.w)
		if z.x1 <= z.x0 {
			z.x1 = z.x0 + 1
		}
		b.zones[s] = append(b.zones[s], z)
		prev[s] = z.kind
		if z.kind.wild() {
			wildRun[s]++
		} else {
			wildRun[s] = 0
		}
		xs[s] = z.x1
	}
}

// zoneAt returns the zone of side s at column x.
func (b *builder) zoneAt(s side, x int) zoneKind {
	for _, z := range b.zones[s] {
		if x >= z.x0 && x < z.x1 {
			return z.kind
		}
	}
	return zoneMeadow
}
