// Command coursegen generates a race course and writes it as JSON, a PNG
// preview drawn with the pixelpace-art export, or both. It is a development
// tool; the API generates courses itself.
//
//	go run ./cmd/coursegen -seed 42 -length 1000 -lanes 4 -png course.png
//	go run ./cmd/coursegen -seed 42 -length 10000 -lanes 8 -json course.json
//	go run ./cmd/coursegen -seed 42 -png part.png -from 400 -to 700   # meters from the start
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/softsrv/pixelpace-api/internal/course"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "coursegen:", err)
		os.Exit(1)
	}
}

func run() error {
	var p course.Params
	var seasonFlag, biomeFlag, jsonPath, pngPath, artDir string
	var from, to, scale int
	var lanes, overlay bool
	flag.Uint64Var(&p.Seed, "seed", 1, "random seed")
	flag.IntVar(&p.LengthMeters, "length", 1000, "race length in meters")
	flag.IntVar(&p.Lanes, "lanes", 4, "number of lanes (boats)")
	flag.StringVar(&seasonFlag, "season", "summer", "spring, summer, autumn or winter")
	flag.StringVar(&biomeFlag, "biome", "mixed", "farmland, woodland or mixed")
	flag.StringVar(&jsonPath, "json", "", "write the course JSON here (- for stdout)")
	flag.StringVar(&pngPath, "png", "", "write a PNG preview here")
	flag.StringVar(&artDir, "art", "../pixelpace-art/dist", "pixelpace-art export, for the preview")
	flag.IntVar(&from, "from", -1, "preview from this many meters past the start (default: the west end)")
	flag.IntVar(&to, "to", -1, "preview to this many meters past the start (default: the east end)")
	flag.IntVar(&scale, "scale", 1, "preview scale")
	flag.BoolVar(&lanes, "lanes-overlay", true, "draw lane lines, start and finish on the preview")
	flag.BoolVar(&overlay, "anchors", false, "draw anchors on the preview")
	flag.Parse()
	p.Season, p.Biome = course.Season(seasonFlag), course.Biome(biomeFlag)

	c, err := course.Generate(p)
	if err != nil {
		return err
	}
	if jsonPath != "" {
		if err := writeJSON(jsonPath, c); err != nil {
			return err
		}
	}
	if pngPath != "" {
		x0, x1 := 0, c.Width*c.TileSize
		if from >= 0 {
			x0 = c.StartX + from*c.PixelsPerMeter
		}
		if to >= 0 {
			x1 = c.StartX + to*c.PixelsPerMeter
		}
		return renderPNG(c, artDir, pngPath, x0, x1, scale, lanes, overlay)
	}
	if jsonPath == "" {
		fmt.Printf("course v%d: %dx%d tiles, %d sprites, %d anchors, %d features\n",
			c.Version, c.Width, c.Height, len(c.Sprites), len(c.Anchors), len(c.Features))
		for _, f := range c.Features {
			fmt.Printf("  %-18s %-10s %-5s x=%d\n", f.Kind, f.Name, f.Side, f.Rect.X)
		}
	}
	return nil
}

func writeJSON(path string, c *course.Course) error {
	if path == "-" {
		return json.NewEncoder(os.Stdout).Encode(c)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(c); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
