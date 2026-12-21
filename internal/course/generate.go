package course

// A stage is one step of building a course. Each stage draws from its own
// random stream, named after it, so adding a stage, or changing what one
// draws, leaves the others' choices alone (though a new stage can still take
// space a later one would have used). Stages run in this order; add new ones
// where they belong and bump Version.
type stage struct {
	name string
	run  func(*builder, *rng)
}

var stages = []stage{
	{"river", (*builder).makeRiver},
	{"zones", (*builder).makeZones},
	{"settlements", (*builder).settlements},
	{"crossings", (*builder).crossings},
	{"farms", (*builder).farms},
	{"cabins", (*builder).cabins},
	{"markers", (*builder).markers},
	{"wild", (*builder).wild},
}

// River before the start line and after the finish, in tiles.
const (
	runInTiles  = 40
	runOutTiles = 40
)

// Generate builds the course for p. It is deterministic: the same Params
// always give the same Course under the same Version.
func Generate(p Params) (*Course, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	startX := runInTiles * TileSize
	finishX := startX + p.LengthMeters*PixelsPerMeter
	w := (finishX+TileSize-1)/TileSize + runOutTiles
	b := newBuilder(p, w, mapHeight(p.Lanes))
	b.startX, b.finishX = startX, finishX
	for _, s := range stages {
		s.run(b, stream(p.Seed, s.name))
	}
	return b.finish()
}
