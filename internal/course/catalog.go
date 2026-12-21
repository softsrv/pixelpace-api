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
	typeBarn     = &buildingType{sheetBarn, [2]int{3, 3}, [2]int{2, 3}, nil}
	typeChapel   = &buildingType{sheetChapel, [2]int{2, 4}, [2]int{3, 3}, nil}
	typeWindmill = &buildingType{sheetWindmill, [2]int{3, 3}, [2]int{3, 3}, nil}
	typeCabin    = &buildingType{sheetCabin, [2]int{3, 2}, [2]int{2, 3},
		map[string][2]int{faceS: {16, 28}, faceE: {0, 40}, faceN: {-16, 28}, faceW: {0, 21}}}
	typeCabinPorch = &buildingType{sheetCabin, [2]int{3, 2}, [2]int{2, 3},
		map[string][2]int{faceS: {20, 30}, faceE: {0, 47}, faceN: {-20, 30}, faceW: {0, 23}}}
	typeCabinGable = &buildingType{sheetCabin, [2]int{2, 3}, [2]int{3, 2},
		map[string][2]int{faceS: {0, 35}, faceE: {-6, 30}, faceN: {0, 29}, faceW: {5, 30}}}
	typeAFrame = &buildingType{sheetCabin, [2]int{2, 2}, [2]int{2, 2},
		map[string][2]int{faceS: {0, 35}, faceE: {-5, 33}, faceN: {0, 30}, faceW: {4, 33}}}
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
	barns       = []building{{typeBarn, "red"}, {typeBarn, "grey"}}
	// Log cabins for cabins in the woods, by biome.
	logCabins = map[Biome][]building{
		Woodland: {
			{typeCabin, "cabin-pine-thatch"}, {typeCabin, "cabin-grey-shingle"}, {typeCabin, "cabin-walnut-sod"},
			{typeCabinPorch, "cabin-porch-honey-sod"}, {typeCabinGable, "cabin-gable-pine-shingle"},
			{typeAFrame, "aframe-walnut-sod"}, {typeAFrame, "aframe-honey-shingle"},
		},
		Mixed: {
			{typeCabin, "cabin-honey-shingle"}, {typeCabin, "cabin-chestnut-moss"}, {typeCabin, "cabin-walnut-plank"},
			{typeCabinPorch, "cabin-porch-chestnut-shingle"}, {typeCabinPorch, "cabin-porch-walnut-thatch"},
			{typeCabinGable, "cabin-gable-chestnut-thatch"}, {typeCabinGable, "cabin-gable-honey-moss"},
			{typeAFrame, "aframe-chestnut-plank"},
		},
		Farmland: {
			{typeCabin, "cabin-honey-shingle"}, {typeCabinPorch, "cabin-porch-honey-sod"},
			{typeCabinGable, "cabin-gable-walnut-plank"}, {typeCabinGable, "cabin-gable-honey-moss"},
		},
	}
)

// treeSet is a weighted choice of tree tags.
type treeSet struct {
	tags    []string
	weights []int
}

// Trees by biome, for woods and forest. Fruit trees only grow in orchards
// and gardens; willows and poplars by the water.
var forestTrees = map[Biome]treeSet{
	Farmland: {[]string{"oak-1", "oak-2", "oak-3", "beech", "chestnut", "linden", "elm", "walnut", "birch-1", "birch-2"}, []int{4, 4, 3, 3, 2, 2, 2, 1, 1, 1}},
	Woodland: {[]string{"fir-1", "fir-2", "spruce", "pine", "birch-1", "birch-2", "beech", "oak-1", "oak-3"}, []int{5, 5, 4, 4, 2, 2, 2, 1, 1}},
	Mixed:    {[]string{"oak-1", "oak-2", "oak-3", "beech", "fir-1", "fir-2", "spruce", "pine", "birch-1", "birch-2", "chestnut", "linden"}, []int{3, 3, 2, 3, 3, 2, 2, 2, 2, 1, 1, 1}},
}

var (
	loneTrees      = []string{"oak-1", "oak-2", "oak-3", "elm", "linden", "chestnut", "beech", "walnut"}
	waterTrees     = []string{"willow", "willow", "poplar", "birch-1"}
	gardenTrees    = []string{"apple-1", "apple-2", "sapling", "linden"}
	orchardTrees   = []string{"apple-1", "apple-2"}
	citrusTrees    = []string{"orange", "lemon"}
	woodsUndergrow = []string{"fern", "fern", "bush-1", "bush-2", "bush-3", "bush-small", "mushrooms", "berry-red", "berry-blue"}
	meadowPlants   = []string{"grass-tuft", "grass-tuft", "tall-grass", "wildflowers", "daisies", "bush-small", "gorse"}
	gardenPlants   = []string{"rose", "daisies", "wildflowers", "lavender", "sunflower", "bush-light", "bush-small"}
	rocks          = []string{"rock-1", "rock-2", "rock-mossy"}
	dockProps      = []string{"barrel", "crate", "crate", "barrel"}
	mooredBoats    = []string{"rowboat", "rowboat", "canoe", "canoe-red", "skiff", "punt"}
	cabinBoats     = []string{"canoe", "canoe-red", "coracle", "raft"}
)

// seasonal filters: what isn't out in a season.
func plantInSeason(tag string, s Season) bool {
	switch s {
	case Winter:
		switch tag {
		case "wildflowers", "daisies", "sunflower", "rose", "lavender", "lily-flower", "mushrooms", "berry-red", "berry-blue":
			return false
		}
	case Spring:
		switch tag {
		case "sunflower", "berry-red", "berry-blue", "mushrooms":
			return false
		}
	case Autumn:
		switch tag {
		case "daisies", "lily-flower":
			return false
		}
	}
	return true
}

// Fence styles in tiles/fence: a tile id is base + the mask of the sides it
// joins (north 1, east 2, south 4, west 8).
const (
	fenceWood  = 0
	fenceStone = 20
	gateClosed = 16
	gateOpen   = 17
)

// Crops in tiles/farm.
const (
	cropTilled = iota
	cropSprouts
	cropLeafy
	cropWheat
	cropCorn
	cropFlowers
	cropLavender
	cropPumpkins
)

var cropNames = []string{"tilled", "sprouts", "leafy", "wheat", "corn", "flowers", "lavender", "pumpkins"}

// cropsIn lists what a general field grows in a season.
func cropsIn(s Season) []int {
	switch s {
	case Spring:
		return []int{cropTilled, cropSprouts, cropSprouts, cropLeafy, cropFlowers}
	case Autumn:
		return []int{cropWheat, cropCorn, cropPumpkins, cropTilled}
	case Winter:
		return []int{cropTilled}
	default:
		return []int{cropWheat, cropWheat, cropCorn, cropLeafy, cropSprouts}
	}
}

// herd is one species group that shares an enclosure. A pen never mixes
// herds: sheep and pigs are different farms, or at least different pens.
type herd struct {
	species string   // the pen anchor's Subject
	tags    []string // livestock tags, weighted by repetition
	// leader is at most one per pen (a rooster), "" for none.
	leader  string
	density int // animals per 100 interior tiles
	min     int
	max     int
	// wall is the percent chance of a low stone wall instead of a fence.
	wall int
	// mud makes the pen floor bare dirt (pigs).
	mud bool
}

var (
	herdSheep   = herd{"sheep", []string{"sheep", "sheep", "sheep", "sheep", "sheep", "sheep-black"}, "", 9, 3, 10, 60, false}
	herdCows    = herd{"cows", []string{"cow", "cow", "cow-brown"}, "", 6, 2, 7, 30, false}
	herdHorses  = herd{"horses", []string{"horse", "horse", "horse-grey"}, "", 4, 1, 4, 0, false}
	herdPigs    = herd{"pigs", []string{"pig"}, "", 14, 2, 5, 0, true}
	herdChicken = herd{"chickens", []string{"chicken", "chicken", "hen-brown"}, "rooster", 30, 3, 8, 0, false}
)

// enclosure is one pen of a farm.
type enclosure struct {
	herd       herd
	minW, maxW int // interior size in tiles
	minH, maxH int
	props      []string // placed beside the pen (a trough, hay)
}

// farmKind is a type of farm. Each farm has one farmhouse, optionally a barn,
// and its own pens and fields, so every farm is something you'd see in the
// country: a sheep farm, a dairy, a pig farm with a vegetable patch.
type farmKind struct {
	name       string
	weight     map[Biome]int
	barn       int // percent chance of a barn
	enclosures []enclosure
	// fields is how many crop fields, from minFields to maxFields.
	minFields, maxFields int
	// crops overrides the season's general crops (lavender farms).
	crops     func(Season) []int
	orchard   []string // tree tags for an orchard, nil for none
	yardProps []string
	// winter is false for farms with nothing to see in winter.
	winter bool
}

var farmKinds = []farmKind{
	{
		name: "sheep", weight: map[Biome]int{Farmland: 4, Woodland: 2, Mixed: 4}, barn: 40,
		enclosures: []enclosure{{herdSheep, 8, 14, 5, 9, []string{"trough", "hay-bale"}}},
		yardProps:  []string{"woodpile", "barrel"}, winter: true,
	},
	{
		name: "dairy", weight: map[Biome]int{Farmland: 4, Woodland: 1, Mixed: 3}, barn: 100,
		enclosures: []enclosure{{herdCows, 8, 13, 5, 8, []string{"trough", "haystack"}}},
		minFields:  0, maxFields: 1, yardProps: []string{"hay-bale", "barrel", "crate"}, winter: true,
	},
	{
		name: "horses", weight: map[Biome]int{Farmland: 2, Woodland: 1, Mixed: 2}, barn: 100,
		enclosures: []enclosure{{herdHorses, 6, 10, 4, 7, []string{"trough", "hay-bale"}}},
		yardProps:  []string{"hay-bale", "barrel"}, winter: true,
	},
	{
		name: "pigs", weight: map[Biome]int{Farmland: 2, Woodland: 2, Mixed: 2}, barn: 30,
		enclosures: []enclosure{{herdPigs, 4, 6, 3, 4, []string{"trough"}}},
		minFields:  1, maxFields: 2, yardProps: []string{"barrel", "woodpile"}, winter: true,
	},
	{
		name: "poultry", weight: map[Biome]int{Farmland: 2, Woodland: 2, Mixed: 2}, barn: 0,
		enclosures: []enclosure{{herdChicken, 3, 5, 2, 4, []string{"crate"}}},
		minFields:  1, maxFields: 2, yardProps: []string{"woodpile", "beehive"}, winter: true,
	},
	{
		name: "arable", weight: map[Biome]int{Farmland: 5, Woodland: 1, Mixed: 3}, barn: 80,
		minFields: 2, maxFields: 4, yardProps: []string{"haystack", "hay-bale", "hay-bale", "crate"}, winter: true,
	},
	{
		name: "mixed", weight: map[Biome]int{Farmland: 3, Woodland: 1, Mixed: 3}, barn: 70,
		enclosures: []enclosure{{herdChicken, 3, 4, 2, 3, []string{"crate"}}},
		minFields:  1, maxFields: 3, yardProps: []string{"haystack", "woodpile", "barrel"}, winter: true,
	},
	{
		name: "orchard", weight: map[Biome]int{Farmland: 2, Woodland: 1, Mixed: 2}, barn: 0,
		orchard: orchardTrees, yardProps: []string{"beehive", "beehive", "crate", "barrel"}, winter: true,
	},
	{
		name: "citrus", weight: map[Biome]int{Farmland: 1, Mixed: 1}, barn: 0,
		orchard: citrusTrees, yardProps: []string{"crate", "crate", "barrel"}, winter: false,
	},
	{
		name: "lavender", weight: map[Biome]int{Farmland: 1, Mixed: 1}, barn: 0,
		minFields: 2, maxFields: 3, crops: func(Season) []int { return []int{cropLavender} },
		yardProps: []string{"beehive", "beehive", "beehive", "crate"}, winter: false,
	},
	{
		name: "market-garden", weight: map[Biome]int{Farmland: 2, Woodland: 1, Mixed: 2}, barn: 0,
		minFields: 3, maxFields: 5,
		crops: func(s Season) []int {
			if s == Winter {
				return []int{cropTilled}
			}
			if s == Autumn {
				return []int{cropPumpkins, cropLeafy, cropTilled, cropPumpkins}
			}
			return []int{cropLeafy, cropSprouts, cropFlowers, cropTilled}
		},
		yardProps: []string{"crate", "barrel", "planter", "well"}, winter: true,
	},
}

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
