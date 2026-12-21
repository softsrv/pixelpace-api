package course

// Scale of every course. A tile is 16 art pixels (the pixelpace-art grid)
// and two meters of river.
const (
	TileSize       = 16
	PixelsPerMeter = 8
	// LaneWidth is the spacing between lane centres, in art pixels. Lanes
	// are closer than a boat is long: boats pass in front of and behind
	// each other, drawn in order of their y.
	LaneWidth = 8
)

// Course is a generated race course: a river from before the start line to
// past the finish, with the country on both banks. Everything is in art
// pixels with y growing downward. Boats row east, left to right, from
// StartX to FinishX; the river flows east too.
//
// Apps draw, in order: Layers "ground" then "decor", the Sprites (and boats)
// sorted by Y (the Sprites already are), then Layer "above" (bridges, which
// boats pass under).
type Course struct {
	Version int    `json:"version"`
	Params  Params `json:"params"`

	TileSize       int `json:"tileSize"`
	PixelsPerMeter int `json:"pixelsPerMeter"`
	// Width and Height of the map, in tiles.
	Width  int `json:"width"`
	Height int `json:"height"`

	// StartX and FinishX are the start and finish lines.
	StartX  int `json:"startX"`
	FinishX int `json:"finishX"`

	Corridor Corridor `json:"corridor"`

	Tilesets []Tileset `json:"tilesets"`
	Layers   []Layer   `json:"layers"`
	Sprites  []Sprite  `json:"sprites"`
	// Anchors are places where things can happen: doors, paths, fishing
	// spots, animal pens, chimneys. Apps spawn moving and animated things
	// (people, smoke, grazing herds) from them, so new kinds of activity
	// need no generator change.
	Anchors  []Anchor  `json:"anchors"`
	Features []Feature `json:"features"`
}

// Corridor is the racing water: Lanes lanes LaneWidth pixels apart, always
// open water and clear of docks, reeds and boats. The river bends, so the
// top of lane 0 is given at every tile edge: Top[i] is at x = i*TileSize,
// and lane j (0-based, from the north) is centred at
// Top + j*LaneWidth + LaneWidth/2. Use LaneY for a smooth line.
type Corridor struct {
	Lanes     int   `json:"lanes"`
	LaneWidth int   `json:"laneWidth"`
	Top       []int `json:"top"`
}

// LaneY returns the centre y of lane at pixel column x, interpolated
// between tile edges.
func (c Corridor) LaneY(lane, x int) int {
	i := max(0, min(x/TileSize, len(c.Top)-2))
	f := max(0, min(x-i*TileSize, TileSize))
	top := c.Top[i] + (c.Top[i+1]-c.Top[i])*f/TileSize
	return top + lane*c.LaneWidth + c.LaneWidth/2
}

// Tileset maps a range of global tile ids to a pixelpace-art tileset, as in
// Tiled: tile id = gid - FirstGID. A gid of 0 is an empty cell.
type Tileset struct {
	Name     string `json:"name"`
	FirstGID int    `json:"firstGid"`
	Count    int    `json:"count"`
}

// Layer is Width*Height gids, row by row from the top-left.
type Layer struct {
	Name string `json:"name"`
	Data []int  `json:"data"`
}

// Sprite is one placed frame of a pixelpace-art sheet. X and Y are where its
// pivot slice goes.
type Sprite struct {
	Asset string `json:"asset"`
	Tag   string `json:"tag"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
	FlipX bool   `json:"flipX,omitempty"`
	// Phase is a start offset in ms for looping animations, so a herd or a
	// row of trees doesn't move in step.
	Phase int `json:"phase,omitempty"`
	// Feature is the index of the Feature this sprite belongs to, or -1.
	Feature int `json:"feature"`
}

// Anchor kinds. Points are in art pixels.
const (
	AnchorDoor       = "door"       // a building's door; X, Y on the doorstep
	AnchorChimney    = "chimney"    // a smoking chimney flue (spawn sprites/smoke)
	AnchorPath       = "path"       // a walkable dirt path, Points a polyline
	AnchorFishing    = "fishing"    // a spot to fish from; Facing toward the water
	AnchorMooring    = "mooring"    // where a boat is tied up
	AnchorPen        = "pen"        // an animal enclosure; Rect inside the fence, Subject the species
	AnchorLoiter     = "loiter"     // somewhere people stand about: a well, a bench
	AnchorSpectators = "spectators" // bank space for a crowd, Rect
	AnchorMarker     = "distance"   // a distance sign; Subject the meters rowed
	AnchorMeadow     = "meadow"     // open grass for butterflies and birds, Rect
	AnchorField      = "field"      // a crop field, Rect, Subject the crop
)

// Anchor is a place apps can bring to life.
type Anchor struct {
	Kind    string   `json:"kind"`
	X       int      `json:"x"`
	Y       int      `json:"y"`
	Points  [][2]int `json:"points,omitempty"`
	Rect    *Rect    `json:"rect,omitempty"`
	Facing  string   `json:"facing,omitempty"`
	Subject string   `json:"subject,omitempty"`
	Feature int      `json:"feature"`
}

// Rect is a pixel rectangle.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// Feature is one thing the generator built: a village, a farm, a bridge. Apps
// can use it for labels ("passing Ashby") and debugging.
type Feature struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	// Side is "north", "south" or "both" (a bridge).
	Side string `json:"side"`
	Rect Rect   `json:"rect"`
}

// Layer and tileset names.
const (
	LayerGround = "ground"
	LayerDecor  = "decor"
	LayerAbove  = "above"
)
