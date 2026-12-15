package studio

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	rawdevelop "github.com/archeopternix/go-rawdevelop"
	"github.com/goccy/go-yaml"
)

type Settings struct {
	RawExposure float64         `json:"raw_exposure_ev"`
	Recover     bool            `json:"highlight_recovery"`
	LinearClip  bool            `json:"linear_clip,omitempty"`
	RawWB       RawWhiteBalance `json:"raw_white_balance,omitempty"`
	// Crop uses oriented, full-resolution pixel coordinates.
	Crop    image.Rectangle `json:"crop"`
	Filters []Adjustment    `json:"filters"`
}

type RawWhiteBalance struct {
	Mode   string          `json:"mode,omitempty"`
	Gains  [3]float64      `json:"gains,omitempty"`
	Region image.Rectangle `json:"sensor_region,omitempty"`
}

type Adjustment struct {
	Type    string  `json:"type"`
	Enabled bool    `json:"enabled"`
	Amount  float64 `json:"amount,omitempty"`
}

func Defaults() Settings {
	return Settings{Filters: []Adjustment{
		{Type: "black_frame"}, {Type: "vignette"}, {Type: "straighten"}, {Type: "rotate"}, {Type: "flip_x"}, {Type: "flip_y"},
		{Type: "white_balance"},
		{Type: "color_cast"}, {Type: "film_fade"}, {Type: "auto_levels"},
		{Type: "exposure", Enabled: true}, {Type: "contrast", Enabled: true},
		{Type: "gamma", Amount: 1}, {Type: "shadows"}, {Type: "highlights"},
		{Type: "saturation", Enabled: true}, {Type: "vibrance"}, {Type: "sharpen"},
	}}
}

func (s Settings) Validate() error {
	if !inRange(s.RawExposure, -3, 3) {
		return errors.New("RAW exposure must be between -3 and 3 EV")
	}
	switch s.RawWB.Mode {
	case "", "as_shot":
	case "manual":
		if s.RawWB.Gains[1] != 1 || !inRange(s.RawWB.Gains[0], .125, 8) || !inRange(s.RawWB.Gains[2], .125, 8) {
			return errors.New("manual RAW white balance needs red and blue gains between 0.125 and 8 with green at 1")
		}
	case "neutral_region":
		if s.RawWB.Region.Dx() < 8 || s.RawWB.Region.Dy() < 8 || s.RawWB.Region.Min.X < 0 || s.RawWB.Region.Min.Y < 0 {
			return errors.New("RAW neutral reference must cover at least 8 × 8 sensor pixels")
		}
	default:
		return fmt.Errorf("unknown RAW white balance mode %q", s.RawWB.Mode)
	}
	if s.Crop != (image.Rectangle{}) && (s.Crop.Empty() || s.Crop.Min.X < 0 || s.Crop.Min.Y < 0 || s.Crop.Max.X > maxPixels || s.Crop.Max.Y > maxPixels) {
		return errors.New("invalid crop coordinates")
	}
	seen := make(map[string]bool)
	for _, step := range s.Filters {
		if seen[step.Type] {
			return fmt.Errorf("duplicate filter %q", step.Type)
		}
		seen[step.Type] = true
		switch step.Type {
		case "exposure":
			if inRange(step.Amount, -3, 3) {
				continue
			}
		case "contrast", "saturation", "vibrance":
			if inRange(step.Amount, -1, 1) {
				continue
			}
		case "shadows", "highlights":
			if inRange(step.Amount, 0, 1) {
				continue
			}
		case "gamma":
			if inRange(step.Amount, .2, 5) {
				continue
			}
		case "rotate":
			if inRange(step.Amount, -180, 180) && math.Mod(step.Amount, 90) == 0 {
				continue
			}
		case "straighten":
			if inRange(step.Amount, -5, 5) {
				continue
			}
		case "color_cast", "film_fade", "auto_levels", "sharpen", "black_frame", "vignette", "white_balance", "flip_x", "flip_y":
			if step.Amount == 0 {
				continue
			}
		}
		return fmt.Errorf("invalid filter setting for %q", step.Type)
	}
	return nil
}

// CalibrationDetails describes the local profile and checks it against this RAW.
func (p Photo) CalibrationDetails(c *Calibration) (string, error) {
	if c == nil {
		return "", errors.New("load a local calibration first")
	}
	s := c.profile.Source
	details := fmt.Sprintf("%s · %s %s\nISO %d · %d × %d · %d-bit · RAW %s · compression %d\nWhite levels (CFA order) %v\n%s\nProfile %s · source %s %s\nCalibration SHA-256 %s",
		c.ID, c.Make, c.Model, c.ISO, c.Width, c.Height, c.Bits, c.RawVersion, c.Compression, c.White,
		c.Provenance, c.profile.ID, s.Project, s.Revision, c.sourceHash)
	if p.Path == "" || p.RGB != "" {
		return details, nil
	}
	_, err := p.development(c, Defaults(), false)
	return details, err
}

func inRange(value, min, max float64) bool {
	return value >= min && value <= max
}

type Calibration struct {
	ID          string    `json:"id"`
	Provenance  string    `json:"provenance"`
	ProfilePath string    `json:"profile"`
	Make        string    `json:"make"`
	Model       string    `json:"model"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Bits        uint8     `json:"bits"`
	ISO         uint32    `json:"iso"`
	RawVersion  string    `json:"raw_version"`
	Compression uint32    `json:"compression"`
	White       []float64 `json:"white"`
	sourceHash  string
	profile     rawdevelop.MatrixProfile
}

func ReadCalibration(path string) (*Calibration, error) {
	data, err := readConfig(path)
	if err != nil {
		return nil, fmt.Errorf("read calibration: %w", err)
	}
	var c Calibration
	if err := decodeConfig(data, &c); err != nil {
		return nil, fmt.Errorf("read calibration: %w", err)
	}
	if c.ID == "" || c.Provenance == "" || c.ProfilePath == "" || c.Make == "" || c.Model == "" ||
		c.Width <= 0 || c.Height <= 0 || c.Bits == 0 || c.Bits > 16 || c.ISO == 0 || c.RawVersion == "" || c.Compression == 0 || len(c.White) != 4 {
		return nil, errors.New("calibration requires identity, provenance, profile, capture mode and four saturation codes")
	}
	for _, white := range c.White {
		if !inRange(white, 1, math.Pow(2, float64(c.Bits))-1) {
			return nil, errors.New("saturation code outside the sensor bit depth")
		}
	}
	profilePath := c.ProfilePath
	if !filepath.IsAbs(profilePath) {
		profilePath = filepath.Join(filepath.Dir(path), profilePath)
	}
	profile, err := readConfig(profilePath)
	if err != nil {
		return nil, fmt.Errorf("read matrix profile: %w", err)
	}
	c.profile, err = rawdevelop.ReadMatrixProfile(bytes.NewReader(profile))
	if err != nil {
		return nil, fmt.Errorf("read matrix profile: %w", err)
	}
	profiles, err := rawdevelop.NewProfileSet(c.profile)
	if err != nil {
		return nil, fmt.Errorf("validate matrix profile: %w", err)
	}
	if _, ok := profiles.Lookup(c.Make, c.Model); !ok {
		return nil, fmt.Errorf("matrix profile %s has no entry for %s %s", c.profile.ID, c.Make, c.Model)
	}
	h := sha256.New()
	h.Write(data)
	h.Write([]byte{0})
	h.Write(profile)
	c.sourceHash = hex.EncodeToString(h.Sum(nil))
	return &c, nil
}

type sidecar struct {
	Version     int      `json:"schema_version"`
	Source      Identity `json:"source"`
	Calibration string   `json:"calibration_sha256,omitempty"`
	Algorithms  string   `json:"algorithms"`
	Settings    Settings `json:"settings"`
}

const algorithms = "rawdecode@3ead195df611 rawdevelop@ab341d1905f9 photofilters@b8e41b9f4922"

func (p Photo) Sidecar(c *Calibration) (Settings, error) {
	data, err := readConfig(p.sidecarPath())
	if errors.Is(err, os.ErrNotExist) && p.ProjectDirectory != "" {
		data, err = readConfig(p.Path + ".rawstudio.yaml")
	}
	if err != nil {
		return Settings{}, err
	}
	var saved sidecar
	if err := decodeYAML(data, &saved); err != nil {
		return Settings{}, fmt.Errorf("read sidecar: %w", err)
	}
	if saved.Version != 1 {
		return Settings{}, fmt.Errorf("unsupported sidecar schema %d", saved.Version)
	}
	if saved.Source.SHA256 != p.Identity.SHA256 || saved.Source.Size != p.Identity.Size {
		return Settings{}, errors.New("sidecar source differs from the current file")
	}
	if saved.Calibration != p.calibrationHash(c) {
		return Settings{}, errors.New("sidecar requires the original calibration")
	}
	if saved.Algorithms != algorithms {
		return Settings{}, errors.New("sidecar uses a different processing version")
	}
	return saved.Settings, saved.Settings.Validate()
}

func (p Photo) Save(ctx context.Context, c *Calibration, settings Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	if err := p.checkSource(); err != nil {
		return err
	}
	if p.RGB == "" && c != nil {
		if _, err := p.development(c, settings, false); err != nil {
			return err
		}
	}
	return writeAtomic(ctx, p.sidecarPath(), true, func(w io.Writer) error {
		data, err := json.Marshal(sidecar{1, p.Identity, p.calibrationHash(c), algorithms, settings})
		if err != nil {
			return err
		}
		data, err = yaml.JSONToYAML(data)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
}

func (p Photo) sidecarPath() string {
	if p.ProjectDirectory == "" {
		return p.Path + ".rawstudio.yaml"
	}
	path := p.Path
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	hash := sha256.Sum256([]byte(path))
	return filepath.Join(p.ProjectDirectory, fmt.Sprintf("%s.%x.rawstudio.yaml", filepath.Base(p.Path), hash[:8]))
}

func (p Photo) calibrationHash(c *Calibration) string {
	if p.RGB != "" || c == nil {
		return ""
	}
	return c.sourceHash
}

func ReadPreset(path string) (Settings, error) {
	data, err := readConfig(path)
	if err != nil {
		return Settings{}, err
	}
	var preset struct {
		Version  int      `json:"schema_version"`
		Settings Settings `json:"settings"`
	}
	if err := decodeYAML(data, &preset); err != nil {
		return Settings{}, err
	}
	if preset.Version != 1 {
		return Settings{}, fmt.Errorf("unsupported preset schema %d", preset.Version)
	}
	return preset.Settings, preset.Settings.Validate()
}

// ReadExportPreset loads export settings with paths relative to the preset file.
func ReadExportPreset(path string) (ExportOptions, error) {
	data, err := readConfig(path)
	if err != nil {
		return ExportOptions{}, err
	}
	var preset struct {
		Version int           `json:"schema_version"`
		Export  ExportOptions `json:"export"`
	}
	preset.Export.Quality = 92
	if err := decodeYAML(data, &preset); err != nil {
		return ExportOptions{}, err
	}
	if preset.Version != 1 {
		return ExportOptions{}, fmt.Errorf("unsupported export preset schema %d", preset.Version)
	}
	if preset.Export.Directory != "" && !filepath.IsAbs(preset.Export.Directory) {
		preset.Export.Directory = filepath.Join(filepath.Dir(path), preset.Export.Directory)
	}
	return preset.Export, preset.Export.validate()
}

func readConfig(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(data) > limit {
		return nil, fmt.Errorf("%s exceeds the configuration size limit", filepath.Base(path))
	}
	return data, err
}

func decodeYAML[T any](data []byte, target *T) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data), yaml.UseOrderedMap())
	var document any
	if err := decoder.Decode(&document); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("expected a single YAML document")
	}
	encoded, err := yaml.MarshalWithOptions(document, yaml.JSON())
	if err != nil {
		return err
	}
	return decodeConfig(encoded, target)
}

func decodeConfig[T any](data []byte, target *T) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("expected a single configuration object")
	}
	if len(bytes.TrimSpace(data)) == 0 || !strings.HasPrefix(strings.TrimSpace(string(data)), "{") {
		return errors.New("expected a configuration object")
	}
	return nil
}

func writeConfig(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
