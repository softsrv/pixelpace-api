// Package course generates race courses: a river from 500 m to 10 km long,
// running west to east for a side-on view, wide enough for the room's
// lanes, through country made of villages,
// hamlets, farms, cabins, woods and meadows, with the odd bridge.
//
// Generate(Params) is deterministic. The same seed, length, lanes, season
// and biome always produce the same Course under the same Version, on any
// machine. The generator uses its own integer RNG (rng.go), never floats,
// math/rand or map order. Every stage (generate.go) and every feature inside
// one draws from its own labelled stream, so one change doesn't reshuffle
// the whole course. TestGolden fails when output changes, as a reminder to
// bump Version.
//
// The output is data for the apps to draw (course.go): Tiled-style tile
// layers, sprites placed by pivot, and Anchors, the places where life can be
// added: doors, paths, fishing spots, pens, chimneys, spectator banks.
// Everything refers to pixelpace-art assets by name and tag. To add art,
// see catalog.go.
//
// Stages, in order:
//
//	river        a meandering corridor for the lanes, two banks that wander on their own
//	             (bays, narrows, straight runs), then smooth shallow and deep bands
//	             that drift on their own, deep pools tapering at their ends
//	zones        each bank split into meadow, woods, forest, farm, village, hamlet, cabin
//	settlements  villages and hamlets: a network of riverside path, wandering main street,
//	             cross lanes, dead ends and back lanes, a green with a chapel; buildings
//	             face whichever path they front (buildings.go)
//	crossings    bridges over the river, continuing alleys or lone footpaths
//	farms        one farmhouse, a barn maybe, single-species pens, fields, orchards
//	cabins       a lone cabin in a clearing, with a path to the water
//	markers      distance signs every 250 m, spectator banks at start and finish
//	wild         trees, plants and rocks by zone; reeds, lilies and willows by the water
//
// Terrain is corner-based (the pixelpace-art land README): each tile corner
// has a level from deep water to grass, and each tile is chosen from its four
// corners. The banks move freely, and smoothWater then raises corners until
// no tile mixes levels the art has no tile for; Generate fails rather than
// emit such a tile.
package course
