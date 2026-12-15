package studio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type ExportOptions struct {
	Directory string `json:"directory,omitempty"`
	Suffix    string `json:"suffix,omitempty"`
	JPEG      bool   `json:"jpeg,omitempty"`
	Quality   int    `json:"quality,omitempty"`
	MaxEdge   int    `json:"max_edge,omitempty"`
	Private   bool   `json:"private,omitempty"`
}

func (options ExportOptions) validate() error {
	if options.JPEG && (options.Quality < 1 || options.Quality > 100) {
		return errors.New("JPEG quality must be between 1 and 100")
	}
	if options.MaxEdge < 0 || options.MaxEdge > maxPixels {
		return errors.New("invalid maximum output edge")
	}
	if strings.ContainsAny(options.Suffix, `<>:"/\|?*`) {
		return errors.New("invalid output suffix")
	}
	return nil
}

func (options ExportOptions) target(source string) (string, error) {
	if source == "" {
		return "", errors.New("select a source to export")
	}
	if err := options.validate(); err != nil {
		return "", err
	}
	source, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	dir := options.Directory
	if dir == "" {
		dir = filepath.Join(filepath.Dir(source), "Export")
	}
	ext := ".png"
	if options.JPEG {
		ext = ".jpg"
	}
	name := filepath.Base(source)
	return filepath.Abs(filepath.Join(dir, strings.TrimSuffix(name, filepath.Ext(name))+options.Suffix+ext))
}

func checkExportTarget(path string) error {
	for _, target := range []string{path, path + ".metadata.json"} {
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("output already exists: %s", target)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Preflight checks all batch targets before any image is developed.
func (options ExportOptions) Preflight(sources []string) []error {
	problems := make([]error, len(sources))
	reserved := make(map[string]string, len(sources))
	for i, source := range sources {
		path, err := options.target(source)
		if err == nil {
			err = checkExportTarget(path)
		}
		if err == nil {
			key := path
			if runtime.GOOS == "windows" {
				key = strings.ToLower(key)
			}
			if previous, found := reserved[key]; found {
				err = fmt.Errorf("batch output collision with %s: %s", previous, path)
			} else {
				reserved[key] = source
			}
		}
		problems[i] = err
	}
	return problems
}

func (p Photo) Export(ctx context.Context, c *Calibration, settings Settings, options ExportOptions, stage func(string)) (string, error) {
	path, err := options.target(p.Path)
	if err != nil {
		return "", err
	}
	if err := checkExportTarget(path); err != nil {
		return "", err
	}
	metaPath := path + ".metadata.json"
	stage("Decoding and developing")
	base, err := p.Develop(ctx, c, settings, true)
	if err != nil {
		return "", err
	}
	stage("Filtering")
	img, _, err := render(ctx, base, settings, options.MaxEdge)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return "", fmt.Errorf("create export directory: %w", err)
	}
	stage("Encoding")
	bits := 16
	if options.JPEG {
		bits = 8
	}
	size := img.Bounds().Size()
	metadata := map[string]any{
		"color_space": "sRGB", "bits_per_channel": bits, "width": size.X, "height": size.Y,
		"orientation": 1, "algorithms": algorithms, "calibration_sha256": p.calibrationHash(c),
	}
	if !options.Private {
		metadata["source_filename"] = filepath.Base(p.Path)
		metadata["source_sha256"] = p.Identity.SHA256
		metadata["camera_make"] = p.Info.Metadata.Make
		metadata["camera_model"] = p.Info.Metadata.Model
		metadata["capture_time"] = p.Info.Metadata.CaptureTimeOriginal
		metadata["capture_offset"] = p.Info.Metadata.CaptureOffset
		metadata["iso"] = p.Info.Metadata.ISO
		metadata["aperture"] = p.Info.Metadata.Aperture
		metadata["lens"] = p.Info.Metadata.Lens
		metadata["exposure_seconds"] = p.Info.Metadata.ExposureSeconds
		metadata["focal_length_mm"] = p.Info.Metadata.FocalLengthMM
	}
	if err := p.checkSource(); err != nil {
		return "", err
	}
	if err := writeAtomic(ctx, metaPath, false, func(w io.Writer) error { return writeConfig(w, metadata) }); err != nil {
		return "", fmt.Errorf("write export metadata: %w", err)
	}
	err = writeAtomic(ctx, path, false, func(w io.Writer) error {
		if options.JPEG {
			// APP1 EXIF records normal orientation and sRGB with no source metadata.
			exif := []byte{
				0xff, 0xe1, 0, 64, 'E', 'x', 'i', 'f', 0, 0,
				'I', 'I', 42, 0, 8, 0, 0, 0, 2, 0,
				0x12, 0x01, 3, 0, 1, 0, 0, 0, 1, 0, 0, 0,
				0x69, 0x87, 4, 0, 1, 0, 0, 0, 38, 0, 0, 0,
				0, 0, 0, 0, 1, 0,
				0x01, 0xa0, 3, 0, 1, 0, 0, 0, 1, 0, 0, 0,
				0, 0, 0, 0,
			}
			return jpeg.Encode(&tagWriter{Writer: w, offset: 2, tag: exif}, jpegImage{img}, &jpeg.Options{Quality: options.Quality})
		}
		// Insert the sRGB chunk after the PNG signature and IHDR.
		chunk := []byte{0, 0, 0, 1, 's', 'R', 'G', 'B', 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint32(chunk[9:], crc32.ChecksumIEEE(chunk[4:9]))
		return png.Encode(&tagWriter{Writer: w, offset: 8 + 12 + 13, tag: chunk}, img)
	})
	if err != nil {
		return "", errors.Join(fmt.Errorf("write export: %w", err), os.Remove(metaPath))
	}
	return path, nil
}

// JPEG has no alpha channel. Convert to opaque 8-bit RGB over black.
type jpegImage struct{ image.Image }

func (jpegImage) ColorModel() color.Model { return color.RGBAModel }
func (img jpegImage) At(x, y int) color.Color {
	r, g, b, _ := img.Image.At(x, y).RGBA()
	return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 255}
}

// The standard encoders do not emit color metadata.
type tagWriter struct {
	io.Writer
	offset int
	tag    []byte
}

func (w *tagWriter) Write(p []byte) (int, error) {
	if w.offset == 0 {
		return w.Writer.Write(p)
	}
	n := min(len(p), w.offset)
	written, err := w.Writer.Write(p[:n])
	w.offset -= written
	if err != nil || w.offset != 0 {
		return written, err
	}
	if _, err := w.Writer.Write(w.tag); err != nil {
		return written, err
	}
	if n == len(p) {
		return written, nil
	}
	rest, err := w.Writer.Write(p[n:])
	return written + rest, err
}

type contextWriter struct {
	ctx context.Context
	io.Writer
}

func (w contextWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.Writer.Write(p)
}

func writeAtomic(ctx context.Context, path string, replace bool, encode func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".rawstudio-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = encode(contextWriter{ctx, f})
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return publish(f.Name(), path, replace)
}
