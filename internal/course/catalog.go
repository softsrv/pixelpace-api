package course

// The catalog is everything the generator knows about the art: which sheets
// exist, how big they are, and which tags go together. Adding art is mostly
// adding data here:
//
//   - A new tag on an existing sheet (another cottage colour, a new tree):
//     add it to the matching set below. It appears wherever the set is used.
//   - A new sheet: add a sheetDef with its canvas size, pivot and footprint
//     (copy them from the pixelpace-art README), then use it in a set.
//   - A new building: add a buildingType with its footprint facing s and
//     facing e, and its chimney per facing (from the README), then add
//     buildings of that type to a set. Every building needs all four
//     facing tags (-s, -e, -n, -w).
//   - A new kind of farm: add a farmKind. A new kind of building group or
//     landscape: add a stage (see generate.go).
//   - Something that moves (villagers, anglers, boats rowing by): spawn it in
//     the app from Anchors. The generator only says where.
//
// TestCatalogMatchesArt checks every sheet and tag here against an export of
// pixelpace-art, when one is checked out next to this repo.

// sheetDef describes one pixelpace-art sprite sheet.
type sheetDef struct {
	asset string
	// Canvas size and pivot, in art pixels, as exported.
	w, h, pivotX, pivotY int
	// footW, footH is the ground the sprite takes up, in tiles; the canvas
	// is centred on it and stands on its bottom edge.
	footW, footH int
}

var (
	sheetTree     = sheetDef{"sprites/tree", 32, 48, 16, 44, 2, 2}
	sheetShrub    = sheetDef{"sprites/shrub", 16, 16, 8, 14, 1, 1}
	sheetProp     = sheetDef{"sprites/prop", 16, 16, 8, 14, 1, 1}
	sheetCottage  = sheetDef{"sprites/cottage", 32, 48, 16, 46, 2, 2}
	sheetHouse    = sheetDef{"sprites/house", 48, 64, 24, 62, 3, 3}
	sheetBarn     = sheetDef{"sprites/barn", 48, 64, 24, 62, 3, 3}
	sheetChapel   = sheetDef{"sprites/chapel", 56, 88, 28, 82, 3, 4}
	sheetWindmill = sheetDef{"sprites/windmill", 48, 80, 24, 72, 3, 4}
	sheetCabin    = sheetDef{"sprites/cabin", 56, 56, 28, 50, 3, 2}
	sheetBoat     = sheetDef{"sprites/boat", 32, 32, 16, 18, 2, 2}
	sheetAnimal   = sheetDef{"sprites/livestock", 32, 32, 16, 28, 2, 2}
	sheetWildlife = sheetDef{"sprites/wildlife", 16, 16, 8, 14, 1, 1}
)

// allSheets lists every sheet the catalog uses, for the art check.
var allSheets = []sheetDef{
	sheetTree, sheetShrub, sheetProp, sheetCottage, sheetHouse, sheetBarn,
	sheetChapel, sheetWindmill, sheetCabin, sheetBoat, sheetAnimal, sheetWildlife,
}

// Facings: the way a building's front door faces. Every building has a tag
// for each, "<name>-<facing>". -s shows the front, -n the back and -e/-w an
// end; never flip a building to get another side.
const (
	faceS = "s"
	faceE = "e"
	faceN = "n"
	faceW = "w"
)

// buildingType is one kind of building on a sheet: how much ground it takes
// and where its chimney is, for each facing.
type buildingType struct {
	sheet sheetDef
	// foot is the footprint in tiles facing s or n; footSide facing e or w.
	foot, footSide [2]int
	// chimney is the flue per facing, relative to the pivot with y up, as
	// in the pixelpace-art README. Missing: no chimney.
	chimney map[string][2]int
}

// footprint is the ground a building takes facing f, in tiles.
func (t *buildingType) footprint(f string) (int, int) {
	if f == faceE || f == faceW {
		return t.footSide[0], t.footSide[1]
	}
	return t.foot[0], t.foot[1]
}

var (
	typeCottage = &buildingType{sheetCottage, [2]int{2, 2}, [2]int{2, 2},
		map[string][2]int{faceS: {7, 32}, faceE: {-1, 38}, faceN: {-7, 31}, faceW: {0, 29}}}
	typeHouse = &buildingType{sheetHouse, [2]int{3, 3}, [2]int{2, 3},
		map[string][2]int{faceS: {15, 38}, faceE: {-1, 53}, faceN: {-15, 38}, faceW: {0, 35}}}
	typeChapel   = &buildingType{sheetChapel, [2]int{2, 4}, [2]int{3, 3}, nil}
	typeWindmill = &buildingType{sheetWindmill, [2]int{3, 3}, [2]int{3, 3}, nil}
)

// building is a building type and its tag, without the facing.
type building struct {
	kind *buildingType
	tag  string
}

func cottage(tag string) building { return building{typeCottage, tag} }
func house(tag string) building   { return building{typeHouse, tag} }

// buildingStyle is how one village builds: most of its buildings come from
// its own style, a few from anywhere, so a village reads as one place
// without every house being the same.
type buildingStyle struct {
	name     string
	houses   []building
	cottages []building
	// biomes this style is found in, with weights.
	weight map[Biome]int
}

var buildingStyles = []buildingStyle{
	{
		name:     "stone",
		houses:   []building{house("stone")},
		cottages: []building{cottage("slate"), cottage("thatch")},
		weight:   map[Biome]int{Farmland: 3, Woodland: 2, Mixed: 3},
	},
	{
		name:     "timber",
		houses:   []building{house("timber"), house("thatch")},
		cottages: []building{cottage("thatch"), cottage("wood")},
		weight:   map[Biome]int{Farmland: 3, Woodland: 4, Mixed: 3},
	},
	{
		name:     "brick",
		houses:   []building{house("brick")},
		cottages: []building{cottage("red"), cottage("blue")},
		weight:   map[Biome]int{Farmland: 3, Woodland: 1, Mixed: 2},
	},
}

var (
	allHouses   = []building{house("timber"), house("stone"), house("brick"), house("thatch")}
	allCottages = []building{cottage("red"), cottage("thatch"), cottage("slate"), cottage("wood"), cottage("blue")}
	chapel      = building{typeChapel, "stone"}
	windmill    = building{typeWindmill, "turn"}
)

var (
	dockProps   = []string{"barrel", "crate", "crate", "barrel"}
	mooredBoats = []string{"rowboat", "rowboat", "canoe", "canoe-red", "skiff", "punt"}
)

// Tilesets, in gid order. Counts are the exported tile counts.
var tilesets = []Tileset{
	{Name: "tiles/water", FirstGID: 1, Count: 32},
	{Name: "tiles/land", FirstGID: 33, Count: 60},
	{Name: "tiles/farm", FirstGID: 93, Count: 8},
	{Name: "tiles/fence", FirstGID: 101, Count: 36},
	{Name: "tiles/bridge", FirstGID: 137, Count: 32},
	{Name: "tiles/dock", FirstGID: 169, Count: 8},
}

func gid(set, id int) int { return tilesets[set].FirstGID + id }

const (
	tsWater = iota
	tsLand
	tsFarm
	tsFence
	tsBridge
	tsDock
)

// Village names are built from these, so every village has one.
var (
	namePrefixes = []string{"Ash", "Bram", "Brook", "Cald", "Elm", "Fern", "Glen", "Hazel", "Kings", "Lark", "Long", "Mill", "Oak", "Pen", "Red", "Rush", "Stan", "Thorn", "Wed", "Wil", "Wych", "Yarn", "Alder", "Beck", "Coll", "Dun", "Fox", "Haw"}
	nameSuffixes = []string{"by", "ford", "ham", "ley", "mere", "stead", "thorpe", "ton", "wick", "well", "bridge", "combe", "field", "hithe", "worth", "den"}
)
