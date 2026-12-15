package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	filters "github.com/archeopternix/go-photofilters"
	rawdecode "github.com/archeopternix/go-rawdecode"
	rawdevelop "github.com/archeopternix/go-rawdevelop"
	"golang.org/x/image/draw"
)

const (
	maxPixels   = 25_000_000
	maxInput    = 128 << 20
	previewEdge = 1600
)

type Identity struct {
	Size     int64     `json:"bytes"`
	Modified time.Time `json:"modified"`
	SHA256   string    `json:"sha256"`
}

type Photo struct {
	Path     string
	Identity Identity
	Info     rawdecode.Info
	RGB      string
}

func Open(ctx context.Context, path string) (Photo, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return Photo{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Photo{}, fmt.Errorf("open source: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Photo{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxInput {
		return Photo{}, errors.New("source must be a regular file of at most 128 MiB")
	}
	p := Photo{Path: path, Identity: Identity{Size: info.Size(), Modified: info.ModTime()}}
	var header [8]byte
	if _, err := f.ReadAt(header[:], 0); err != nil && err != io.EOF {
		return p, fmt.Errorf("read source signature: %w", err)
	}
	switch {
	case header[0] == 0xff && header[1] == 0xd8:
		p.RGB = "jpeg"
	case string(header[:]) == "\x89PNG\r\n\x1a\n":
		p.RGB = "png"
	default:
		detected, err := rawdecode.Detect(ctx, f, info.Size())
		p.Info.Detection = detected
		if err != nil {
			return p, fmt.Errorf("detect RAW content: %w", err)
		}
		if detected.Format == rawdecode.RW2 || detected.Format == rawdecode.RWL || detected.Format == rawdecode.PanasonicRAW {
			p.Info, err = rawdecode.ReadMetadata(ctx, f, info.Size(), rawdecode.Options{MaxPixels: maxPixels})
			if err != nil {
				return p, fmt.Errorf("read %s metadata: %w", detected.Format, err)
			}
		}
		if detected.Support != rawdecode.SupportedCandidate {
			camera := strings.TrimSpace(detected.Make + " " + detected.Model)
			if camera != "" {
				return p, fmt.Errorf("%w: %s (%s)", rawdecode.ErrUnsupportedFormat, detected.Format, camera)
			}
			return p, fmt.Errorf("%w: %s", rawdecode.ErrUnsupportedFormat, detected.Format)
		}
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, contextReader{ctx, f}); err != nil {
		return p, fmt.Errorf("read source identity: %w", err)
	}
	p.Identity.SHA256 = hex.EncodeToString(hash.Sum(nil))
	return p, p.checkSource()
}

func (p Photo) checkSource() error {
	info, err := os.Stat(p.Path)
	if err != nil {
		return fmt.Errorf("check source: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() != p.Identity.Size || !info.ModTime().Equal(p.Identity.Modified) {
		return errors.New("the source changed on disk; reopen it")
	}
	return nil
}

type Base struct {
	Image    image.Image
	Size     image.Point
	Embedded bool
	Warnings []string
}

func (p Photo) Develop(ctx context.Context, c *Calibration, settings Settings, final bool) (Base, error) {
	if err := settings.Validate(); err != nil {
		return Base{}, err
	}
	if err := p.checkSource(); err != nil {
		return Base{}, err
	}
	if p.RGB != "" {
		rgb, err := p.readRGB(ctx)
		if err != nil {
			return Base{}, err
		}
		base := Base{Image: rgb, Size: rgb.Bounds().Size(), Warnings: []string{"RGB input is interpreted as sRGB."}}
		if !final {
			base.Image = DisplayImage(rgb)
		}
		return base, p.checkSource()
	}
	options, calErr := p.development(c, settings, final)
	if final && calErr != nil {
		return Base{}, calErr
	}
	sensor, err := rawdecode.DecodeFile(ctx, p.Path, rawdecode.Options{MaxPixels: maxPixels, IncludePreview: calErr != nil})
	if err != nil {
		return Base{}, fmt.Errorf("decode %s: %w", p.Info.Detection.Format, err)
	}
	if err := p.checkSource(); err != nil {
		return Base{}, err
	}
	if calErr != nil {
		config, err := jpeg.DecodeConfig(bytes.NewReader(sensor.PreviewJPEG))
		if err == nil && validDimensions(config.Width, config.Height) {
			if img, err := jpeg.Decode(contextReader{ctx, bytes.NewReader(sensor.PreviewJPEG)}); err == nil {
				return Base{Image: DisplayImage(img), Size: img.Bounds().Size(), Embedded: true}, calErr
			}
		}
		return Base{}, calErr
	}
	result, err := rawdevelop.DevelopDetailed(ctx, sensor, options)
	if err != nil {
		return Base{}, fmt.Errorf("develop RAW: %w", err)
	}
	base := Base{Image: result.Image, Size: result.Image.Bounds().Size(), Warnings: append(sensor.Info.Warnings, result.Warnings...)}
	if result.Info.ClippedSensorSites > 0 {
		base.Warnings = append(base.Warnings, fmt.Sprintf("%d RAW sensor sites reached the saturation threshold", result.Info.ClippedSensorSites))
	}
	if !final {
		base.Image = DisplayImage(result.Image)
	}
	return base, ctx.Err()
}

func (p Photo) development(c *Calibration, settings Settings, final bool) (rawdevelop.Options, error) {
	if c == nil {
		return rawdevelop.Options{}, fmt.Errorf("%w: select a verified calibration for %s", rawdevelop.ErrMissingCalibration, p.Info.Metadata.Model)
	}
	m, s := p.Info.Metadata, p.Info.Sensor
	if !strings.EqualFold(c.Make, strings.TrimSpace(m.Make)) || !strings.EqualFold(c.Model, strings.TrimSpace(m.Model)) ||
		c.Width != s.Width || c.Height != s.Height || c.Bits != s.BitsPerSample ||
		c.ISO != m.ISO || c.RawVersion != m.RawVersion || c.Compression != m.Compression || len(s.BlackLevels) != 4 {
		return rawdevelop.Options{}, fmt.Errorf("%w: %s does not match %s %s, ISO %d, %d-bit, %d × %d, RAW %s, compression %d", rawdevelop.ErrMissingCalibration,
			c.ID, m.Make, m.Model, m.ISO, s.BitsPerSample, s.Width, s.Height, m.RawVersion, m.Compression)
	}
	black := make([]float64, 4)
	for i, level := range s.BlackLevels {
		black[i] = float64(level)
	}
	options := rawdevelop.Options{
		MatrixProfile: &c.profile, Levels: &rawdevelop.SensorLevels{Black: black, White: c.White},
		ExposureEV: settings.RawExposure, MaxPixels: maxPixels, MaxWorkingBytes: 512 << 20,
	}
	if final {
		options.Demosaic = rawdevelop.DemosaicRCD
	}
	if settings.Recover {
		options.Highlight = rawdevelop.HighlightRecover
	}
	return options, nil
}

func Render(ctx context.Context, base Base, settings Settings) (image.Image, []filters.Diagnostics, error) {
	return render(ctx, base, settings, 0)
}

func render(ctx context.Context, base Base, settings Settings, maxEdge int) (image.Image, []filters.Diagnostics, error) {
	if err := settings.Validate(); err != nil {
		return nil, nil, err
	}
	if base.Image == nil || base.Embedded {
		return nil, nil, errors.New("a developed image is required")
	}
	var steps []filters.Filter
	outputSize := base.Image.Bounds().Size()
	if settings.Crop != (image.Rectangle{}) {
		if !settings.Crop.In(image.Rectangle{Max: base.Size}) {
			return nil, nil, errors.New("crop is outside the oriented image")
		}
		size := base.Image.Bounds().Size()
		r := settings.Crop
		rect := image.Rect(r.Min.X*size.X/base.Size.X, r.Min.Y*size.Y/base.Size.Y,
			(r.Max.X*size.X+base.Size.X-1)/base.Size.X, (r.Max.Y*size.Y+base.Size.Y-1)/base.Size.Y)
		crop, err := filters.NewCrop(filters.CropConfig{Rect: rect.Add(base.Image.Bounds().Min)})
		if err != nil {
			return nil, nil, err
		}
		steps = append(steps, crop)
		outputSize = rect.Size()
	}
	if max(outputSize.X, outputSize.Y) <= maxEdge {
		maxEdge = 0
	}
	for _, step := range settings.Filters {
		if !step.Enabled {
			continue
		}
		filter, err := makeFilter(step)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", step.Type, err)
		}
		if step.Type == "sharpen" && maxEdge > 0 {
			steps = append(steps, resizeFilter(maxEdge))
			maxEdge = 0
		}
		if filter != nil {
			steps = append(steps, filter)
		}
	}
	if maxEdge > 0 {
		steps = append(steps, resizeFilter(maxEdge))
	}
	pipeline, err := filters.NewPipeline(steps...)
	if err != nil {
		return nil, nil, err
	}
	result, err := pipeline.Apply(ctx, base.Image)
	return result.Image, result.Steps, err
}

func makeFilter(step Adjustment) (filters.Filter, error) {
	switch step.Type {
	case "color_cast":
		return filters.NewColorCast()
	case "film_fade":
		return filters.NewFilmFade()
	case "auto_levels":
		return filters.NewAutoLevels()
	case "sharpen":
		return filters.NewSharpen()
	}
	if step.Amount == 0 {
		return nil, nil
	}
	switch step.Type {
	case "exposure":
		cfg := filters.DefaultExposureConfig()
		cfg.EV = step.Amount
		return filters.NewExposure(cfg)
	case "contrast":
		cfg := filters.DefaultContrastConfig()
		cfg.Amount = step.Amount
		return filters.NewContrast(cfg)
	case "saturation":
		cfg := filters.DefaultSaturationConfig()
		cfg.Amount = step.Amount
		return filters.NewSaturation(cfg)
	}
	return nil, fmt.Errorf("unknown filter %q", step.Type)
}

func DisplayImage(img image.Image) image.Image {
	if max(img.Bounds().Dx(), img.Bounds().Dy()) <= previewEdge {
		return img
	}
	return scale(img, previewEdge)
}

type resizeFilter int

func (edge resizeFilter) Apply(ctx context.Context, img image.Image) (filters.Result, error) {
	if err := ctx.Err(); err != nil {
		return filters.Result{}, err
	}
	result := scale(img, int(edge))
	return filters.Result{Image: result, Diagnostics: filters.Diagnostics{
		Filter: "resize", Applied: result.Bounds().Size() != img.Bounds().Size(),
	}}, ctx.Err()
}

func scale(img image.Image, maxEdge int) *image.NRGBA64 {
	size := img.Bounds().Size()
	edge := max(size.X, size.Y)
	if edge <= maxEdge {
		dst := image.NewNRGBA64(image.Rectangle{Max: size})
		draw.Draw(dst, dst.Bounds(), img, img.Bounds().Min, draw.Src)
		return dst
	}
	dst := image.NewNRGBA64(image.Rect(0, 0, max(1, size.X*maxEdge/edge), max(1, size.Y*maxEdge/edge)))
	draw.BiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

func validDimensions(width, height int) bool {
	return width > 0 && height > 0 && width <= maxPixels/height
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}
