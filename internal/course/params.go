package course

import (
	"errors"
	"fmt"
)

// Version identifies the generator's output. The same Params give the same
// Course only under the same Version: bump it whenever a change alters the
// output for existing inputs (the golden test in course_test.go fails until
// you do). Store it with anything that must reproduce a course later.
const Version = 2

// Length bounds of a course, in meters (the Preset catalog's range).
const (
	MinLengthMeters = 500
	MaxLengthMeters = 10000
	MaxLanes        = 8
)

// Season changes what the generator places: crops, flowers, whether animals
// are out. The art is summer-only for now; apps resolve seasonal art by name
// (see the pixelpace-art README).
type Season string

const (
	Spring Season = "spring"
	Summer Season = "summer"
	Autumn Season = "autumn"
	Winter Season = "winter"
)

// Biome sets the mix of country the river runs through.
type Biome string

const (
	// Farmland is open country: farms, villages, hedgerows, the odd copse.
	Farmland Biome = "farmland"
	// Woodland is forest with clearings: cabins, hamlets, few farms.
	Woodland Biome = "woodland"
	// Mixed is somewhere in between.
	Mixed Biome = "mixed"
)

// Params are the inputs of a course. The same Params and Version always give
// the same Course.
type Params struct {
	// Seed picks the course; any value is valid. It travels as a JSON string
	// because JavaScript numbers can't hold every 64-bit integer.
	Seed uint64 `json:"seed,string"`
	// LengthMeters is the race distance from start line to finish line.
	LengthMeters int `json:"lengthMeters"`
	// Lanes is the number of boats racing (racers plus any pacer); more
	// lanes make a wider river.
	Lanes  int    `json:"lanes"`
	Season Season `json:"season"`
	Biome  Biome  `json:"biome"`
}

var ErrInvalidParams = errors.New("invalid course parameters")

// Validate reports whether p can be generated.
func (p Params) Validate() error {
	if p.LengthMeters < MinLengthMeters || p.LengthMeters > MaxLengthMeters {
		return fmt.Errorf("%w: length must be %d to %d meters", ErrInvalidParams, MinLengthMeters, MaxLengthMeters)
	}
	if p.Lanes < 1 || p.Lanes > MaxLanes {
		return fmt.Errorf("%w: lanes must be 1 to %d", ErrInvalidParams, MaxLanes)
	}
	switch p.Season {
	case Spring, Summer, Autumn, Winter:
	default:
		return fmt.Errorf("%w: unknown season %q", ErrInvalidParams, p.Season)
	}
	switch p.Biome {
	case Farmland, Woodland, Mixed:
	default:
		return fmt.Errorf("%w: unknown biome %q", ErrInvalidParams, p.Biome)
	}
	return nil
}
