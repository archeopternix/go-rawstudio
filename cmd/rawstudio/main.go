package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"

	"github.com/archeopternix/go-rawstudio/internal/studio"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	calibration := flag.String("calibration", "", "verified capture calibration JSON file")
	headless := flag.Bool("export", false, "export files without opening the desktop")
	out := flag.String("out", "", "export directory (default: Export beside each source)")
	suffix := flag.String("suffix", "", "output basename suffix")
	jpeg := flag.Bool("jpeg", false, "export 8-bit JPEG instead of 16-bit PNG")
	quality := flag.Int("quality", 92, "JPEG quality (1-100)")
	maxEdge := flag.Int("max-edge", 0, "maximum output edge in pixels (0 for native size)")
	private := flag.Bool("private", false, "omit source details from export metadata")
	flag.Parse()
	var c *studio.Calibration
	if *calibration != "" {
		var err error
		c, err = studio.ReadCalibration(*calibration)
		if err != nil {
			return err
		}
	}
	options := studio.ExportOptions{Directory: *out, Suffix: *suffix, JPEG: *jpeg, Quality: *quality, MaxEdge: *maxEdge, Private: *private}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if !*headless {
		return desktop(ctx, c, options, flag.Args())
	}
	if flag.NArg() == 0 {
		return errors.New("pass at least one source path with -export")
	}
	var failures []error
	for _, path := range flag.Args() {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		photo, err := studio.Open(ctx, path)
		if err == nil {
			settings, sidecarErr := photo.Sidecar(c)
			if errors.Is(sidecarErr, os.ErrNotExist) {
				settings, sidecarErr = studio.Defaults(), nil
			}
			err = sidecarErr
			if err == nil {
				var output string
				output, err = photo.Export(ctx, c, settings, options, func(stage string) { log.Printf("%s: %s", path, stage) })
				if err == nil {
					fmt.Println(output)
				}
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", path, err))
		}
	}
	return errors.Join(failures...)
}
