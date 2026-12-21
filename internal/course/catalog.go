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
