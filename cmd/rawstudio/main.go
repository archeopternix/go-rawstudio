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
	project := flag.String("project", "", "writable project folder for sidecars")
	preset := flag.String("export-preset", "", "export preset YAML file")
	rawMemory := flag.Uint64("raw-memory-mib", 512, "RAW development working allocation limit in MiB")
	windowConfig := flag.String("window-config", "", "desktop preferences file (default: user configuration directory)")
	flag.Parse()
	if *rawMemory < 1 || *rawMemory > 4096 {
		return errors.New("RAW development allocation limit must be between 1 and 4096 MiB")
	}
	rawWorkingBytes := *rawMemory << 20
	var c *studio.Calibration
	if *calibration != "" {
		var err error
		c, err = studio.ReadCalibration(*calibration)
		if err != nil {
			return err
		}
	}
	options := studio.ExportOptions{Directory: *out, Suffix: *suffix, JPEG: *jpeg, Quality: *quality, MaxEdge: *maxEdge, Private: *private}
	if *preset != "" {
		var err error
		options, err = studio.ReadExportPreset(*preset)
		if err != nil {
			return err
		}
		flag.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "out":
				options.Directory = *out
			case "suffix":
				options.Suffix = *suffix
			case "jpeg":
				options.JPEG = *jpeg
			case "quality":
				options.Quality = *quality
			case "max-edge":
				options.MaxEdge = *maxEdge
			case "private":
				options.Private = *private
			}
		})
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if !*headless {
		return desktop(ctx, c, options, *project, *windowConfig, rawWorkingBytes, flag.Args())
	}
	if flag.NArg() == 0 {
		return errors.New("pass at least one source path with -export")
	}
	var failures []error
	preflight := options.Preflight(flag.Args())
	for i, path := range flag.Args() {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		if preflight[i] != nil {
			failures = append(failures, fmt.Errorf("%s: %w", path, preflight[i]))
			continue
		}
		photo, err := studio.Open(ctx, path)
		if err == nil {
			photo.ProjectDirectory = *project
			photo.RawWorkingBytes = rawWorkingBytes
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
