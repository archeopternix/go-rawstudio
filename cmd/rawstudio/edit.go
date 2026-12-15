package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	rawdecode "github.com/archeopternix/go-rawdecode"
	"github.com/archeopternix/go-rawstudio/internal/studio"
	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/goyui/media"
)

func (e *editor) updateControls() {
	item := e.current
	if item == nil || !item.opened {
		e.replace(e.controls, yui.Text("Open an editable image to adjust it"))
		return
	}
	settings := item.settings
	group := []yui.Component{yui.Text("Adjustments").Bold()}
	slider := func(label, key string, low, high, value, reset, step float64, change func(*studio.Settings, float64)) {
		signal := yui.NewValue(float32(value))
		group = append(group, yui.TextFunc(func() string { return fmt.Sprintf("%s  %.2f", label, signal.Get()) }, yui.Observe(signal)),
			yui.Slider(label, float32(low), float32(high), float32(step), signal, func(next float32) {
				e.change(key, func(s *studio.Settings) { change(s, float64(next)) })
			}),
			yui.Button("Reset "+label).Small().OnClick(func() {
				signal.Set(float32(reset))
				e.change("", func(s *studio.Settings) { change(s, reset) })
			}))
	}
	if item.photo.RGB == "" {
		slider("RAW exposure (EV)", "raw", -3, 3, settings.RawExposure, 0, .05, func(s *studio.Settings, n float64) { s.RawExposure = n })
		group = append(group,
			e.checkbox("Highlight recovery", settings.Recover, func(s *studio.Settings, value bool) { s.Recover = value }),
			e.checkbox("Linear clipping (RAW tone)", settings.LinearClip, func(s *studio.Settings, value bool) { s.LinearClip = value }),
			yui.Button("RAW white balance").OnClick(e.whiteBalance))
	}
	for _, spec := range []struct {
		name, id                string
		min, max, initial, step float64
	}{
		{"Black-frame removal", "black_frame", 0, 0, 0, 0}, {"Automatic vignette correction", "vignette", 0, 0, 0, 0},
		{"Straighten (°)", "straighten", -5, 5, 0, .05}, {"Rotate (°)", "rotate", -180, 180, 0, 90},
		{"Flip horizontal", "flip_x", 0, 0, 0, 0}, {"Flip vertical", "flip_y", 0, 0, 0, 0},
		{"RGB white balance", "white_balance", 0, 0, 0, 0},
		{"Color cast correction", "color_cast", 0, 0, 0, 0}, {"Film fade correction", "film_fade", 0, 0, 0, 0},
		{"Auto levels", "auto_levels", 0, 0, 0, 0}, {"RGB exposure (EV)", "exposure", -3, 3, 0, .05},
		{"Contrast", "contrast", -1, 1, 0, .05}, {"Gamma", "gamma", .2, 5, 1, .05},
		{"Shadows", "shadows", 0, 1, 0, .05}, {"Highlights", "highlights", 0, 1, 0, .05},
		{"Saturation", "saturation", -1, 1, 0, .05}, {"Vibrance", "vibrance", -1, 1, 0, .05},
		{"Output sharpen", "sharpen", 0, 0, 0, 0},
	} {
		amount, enabled := spec.initial, false
		for _, adjustment := range settings.Filters {
			if adjustment.Type == spec.id {
				enabled = adjustment.Enabled
				if enabled {
					amount = adjustment.Amount
				}
			}
		}
		if spec.min != spec.max {
			slider(spec.name, spec.id, spec.min, spec.max, amount, spec.initial, spec.step, func(s *studio.Settings, value float64) {
				step := adjustment(s, spec.id)
				step.Amount, step.Enabled = value, true
			})
		} else {
			group = append(group, e.checkbox(spec.name, enabled, func(s *studio.Settings, value bool) { adjustment(s, spec.id).Enabled = value }))
		}
	}
	group = append(group, yui.Button("Reset all adjustments").OnClick(func() {
		e.change("", func(s *studio.Settings) { *s = studio.Defaults() })
		e.updateControls()
	}), yui.Button("Reset crop").OnClick(func() {
		e.change("", func(s *studio.Settings) { s.Crop = image.Rectangle{} })
	}), yui.Button("Use detected frame crop").OnClick(func() {
		if e.detectedCrop.Empty() {
			e.status.Set("Enable black-frame removal and render a frame estimate first.")
			return
		}
		e.change("", func(s *studio.Settings) {
			s.Crop = e.detectedCrop
			adjustment(s, "black_frame").Enabled = false
		})
		e.updateControls()
	}))
	e.replace(e.controls, yui.Column().Gap(7).Children(group...))
}

func (e *editor) whiteBalance() {
	item := e.current
	if e.locked || item == nil || !item.opened || item.photo.RGB != "" {
		return
	}
	old := item.settings.RawWB
	mode := yui.NewValue(0)
	if old.Mode == "manual" {
		mode.Set(1)
	} else if old.Mode == "neutral_region" {
		mode.Set(2)
	}
	red, blue := yui.NewValue(max(125, int(old.Gains[0]*1000))), yui.NewValue(max(125, int(old.Gains[2]*1000)))
	if old.Mode != "manual" {
		red.Set(1000)
		blue.Set(1000)
	}
	sensor := item.photo.Info.Sensor
	r := old.Region
	if r.Empty() {
		r = image.Rect(sensor.Width/2-16, sensor.Height/2-16, sensor.Width/2+16, sensor.Height/2+16)
	}
	x, y := yui.NewValue(r.Min.X), yui.NewValue(r.Min.Y)
	width, height := yui.NewValue(r.Dx()), yui.NewValue(r.Dy())
	content := yui.Column().Gap(8).Children(
		yui.Dropdown("Mode", []string{"As shot", "Manual gains", "Neutral sensor region"}, mode),
		yui.Text("Manual gains use thousandths. Green is fixed at 1000."),
		yui.Row().Gap(8).Children(yui.IntegerField("Red gain", red, 125, 8000, nil), yui.IntegerField("Blue gain", blue, 125, 8000, nil)),
		yui.Text(fmt.Sprintf("Neutral reference uses absolute sensor pixels (%d × %d).", sensor.Width, sensor.Height)),
		yui.Row().Gap(8).Children(yui.IntegerField("Left", x, 0, sensor.Width-8, nil), yui.IntegerField("Top", y, 0, sensor.Height-8, nil)),
		yui.Row().Gap(8).Children(yui.IntegerField("Width", width, 8, sensor.Width, nil), yui.IntegerField("Height", height, 8, sensor.Height, nil)))
	e.app.ShowError("RAW white balance", e.app.ShowDialog("RAW white balance", content, nil,
		yui.DialogAction{Label: "Cancel"}, yui.DialogAction{Label: "Apply", Default: true, Action: func() {
			if e.current != item {
				return
			}
			var wb studio.RawWhiteBalance
			switch mode.Get() {
			case 1:
				wb.Mode, wb.Gains = "manual", [3]float64{float64(red.Get()) / 1000, 1, float64(blue.Get()) / 1000}
			case 2:
				wb.Mode, wb.Region = "neutral_region", image.Rect(x.Get(), y.Get(), x.Get()+width.Get(), y.Get()+height.Get())
				if !wb.Region.In(image.Rect(0, 0, sensor.Width, sensor.Height)) {
					e.status.Set("The neutral reference extends beyond the sensor.")
					return
				}
			}
			e.change("", func(s *studio.Settings) { s.RawWB = wb })
		}}))
}

func (e *editor) calibrationDetails() {
	var photo studio.Photo
	if e.current != nil && e.current.opened {
		photo = e.current.photo
	}
	details, err := photo.CalibrationDetails(e.cal)
	if err != nil {
		details += "\n" + err.Error()
	} else if photo.Path != "" && photo.RGB == "" {
		details += "\nMatches selected RAW."
	}
	e.app.Alert("Calibration details", strings.TrimSpace(details))
}
func (e *editor) checkbox(label string, value bool, change func(*studio.Settings, bool)) yui.Component {
	signal := yui.NewValue(value)
	return yui.CheckboxWith(label, signal, yui.CheckboxOptions{OnChange: func(checked bool) {
		e.change("", func(s *studio.Settings) { change(s, checked) })
	}})
}

func adjustment(s *studio.Settings, id string) *studio.Adjustment {
	for i := range s.Filters {
		if s.Filters[i].Type == id {
			return &s.Filters[i]
		}
	}
	if id != "sharpen" {
		for i, step := range s.Filters {
			if step.Type == "sharpen" {
				s.Filters = slices.Insert(s.Filters, i, studio.Adjustment{Type: id})
				return &s.Filters[i]
			}
		}
	}
	s.Filters = append(s.Filters, studio.Adjustment{Type: id})
	return &s.Filters[len(s.Filters)-1]
}

func (e *editor) change(slider string, apply func(*studio.Settings)) {
	item := e.current
	if e.locked || item == nil || !item.opened {
		return
	}
	next := item.settings
	next.Filters = slices.Clone(next.Filters)
	apply(&next)
	if err := next.Validate(); err != nil {
		e.status.Set(err.Error())
		return
	}
	if next.RawExposure == item.settings.RawExposure && next.Recover == item.settings.Recover &&
		next.LinearClip == item.settings.LinearClip && next.RawWB == item.settings.RawWB &&
		next.Crop == item.settings.Crop && slices.Equal(next.Filters, item.settings.Filters) {
		return
	}
	now := time.Now()
	if slider == "" || slider != e.lastSlider || now.Sub(e.lastDrag) > 400*time.Millisecond {
		item.undo = pushHistory(item.undo, item.settings)
	}
	e.lastSlider, e.lastDrag = slider, now
	item.settings, item.redo, item.dirty = next, nil, true
	e.render(false, slider != "")
}

func pushHistory(history []studio.Settings, current studio.Settings) []studio.Settings {
	if len(history) == 32 {
		history = history[1:]
	}
	return append(history, current)
}

func (e *editor) history(redo bool) {
	item := e.current
	if e.locked || item == nil {
		return
	}
	from, to := &item.undo, &item.redo
	if redo {
		from, to = to, from
	}
	if n := len(*from); n > 0 {
		*to = pushHistory(*to, item.settings)
		item.settings = (*from)[n-1]
		*from = (*from)[:n-1]
		item.dirty, e.lastSlider = true, ""
		e.updateControls()
		e.render(false, false)
	}
}

func (e *editor) copyEdits() {
	if e.current != nil && e.current.opened {
		settings := e.current.settings
		e.clipboard = &settings
		e.status.Set("Copied edit settings.")
	}
}

func (e *editor) pasteEdits() {
	if e.clipboard == nil {
		e.status.Set("Copy edit settings first.")
		return
	}
	e.applyPreset(*e.clipboard)
}

type namedPreset struct {
	name                           string
	exposure, contrast, saturation float64
	auto                           string
	recover                        bool
}

func builtinPresets() []namedPreset {
	return []namedPreset{
		{name: "Neutral RAW"},
		{name: "Natural Photo", contrast: .1, saturation: .05},
		{name: "High Dynamic Range", exposure: .15, contrast: -.15, recover: true},
		{name: "Portrait", contrast: -.1, saturation: -.05},
		{name: "Landscape", contrast: .15, saturation: .15},
		{name: "Vintage Slide", contrast: -.1, saturation: -.15},
		{name: "Orange Cast Removal", auto: "color_cast"},
		{name: "Faded Film", auto: "film_fade"},
		{name: "Archival Master", recover: true},
	}
}

func (p namedPreset) settings() studio.Settings {
	s := studio.Defaults()
	adjustment(&s, "exposure").Amount = p.exposure
	adjustment(&s, "contrast").Amount = p.contrast
	adjustment(&s, "saturation").Amount = p.saturation
	if p.auto != "" {
		adjustment(&s, p.auto).Enabled = true
	}
	s.Recover = p.recover
	return s
}

func (e *editor) applyPreset(settings studio.Settings) {
	if e.locked {
		return
	}
	targets := e.selectedFiles()
	if len(targets) == 0 {
		e.status.Set("Select one or more files first.")
		return
	}
	for _, item := range targets {
		item.undo = pushHistory(item.undo, item.settings)
		item.settings, item.redo, item.dirty = settings, nil, true
	}
	e.lastSlider = ""
	e.refreshRows()
	e.updateControls()
	e.render(false, false)
}

func (e *editor) selectedFiles() []*entry {
	var targets []*entry
	for i, item := range e.files {
		if e.selected[i] {
			targets = append(targets, item)
		}
	}
	return targets
}

func (e *editor) compare() {
	if e.locked {
		return
	}
	if e.base.Image == nil || e.source.Get() == nil {
		e.status.Set("Render a fast preview to compare the developed baseline.")
		return
	}
	baseline, edited := e.base.Image, e.source.Get()
	if baseline.Bounds().Size() != edited.Bounds().Size() {
		e.status.Set("Comparison requires matching image dimensions. Reset crop to compare.")
		return
	}
	e.alternate = true
	e.replace(e.canvas, yui.Column().Gap(8).Children(
		media.ImageComparison(baseline, edited, "Developed baseline / edited", yui.NewValue(float32(.5)), nil),
		yui.Button("Return to image").OnClick(e.showViewer)))
}

func (e *editor) crop() {
	if e.base.Image == nil || e.current == nil {
		e.status.Set("Render a fast preview to crop.")
		return
	}
	base := e.base
	bounds := base.Image.Bounds()
	full := base.Size
	crop := e.current.settings.Crop
	selection := image.Rect(crop.Min.X*bounds.Dx()/full.X, crop.Min.Y*bounds.Dy()/full.Y,
		(crop.Max.X*bounds.Dx()+full.X-1)/full.X, (crop.Max.Y*bounds.Dy()+full.Y-1)/full.Y).Add(bounds.Min)
	e.alternate = true
	closeCrop := e.showViewer
	e.replace(e.canvas, media.CropEditor(base.Image, "Crop", yui.NewValue(selection), nil, func(r image.Rectangle) error {
		r = r.Sub(bounds.Min)
		e.change("", func(s *studio.Settings) {
			s.Crop = image.Rect(r.Min.X*full.X/bounds.Dx(), r.Min.Y*full.Y/bounds.Dy(),
				(r.Max.X*full.X+bounds.Dx()-1)/bounds.Dx(), (r.Max.Y*full.Y+bounds.Dy()-1)/bounds.Dy())
		})
		closeCrop()
		return nil
	}, closeCrop))
}

func (e *editor) save() {
	item := e.current
	if e.locked || item == nil || !item.opened {
		return
	}
	if item.sidecarErr != nil {
		e.app.ShowError("Save edits", e.app.Confirm("Replace sidecar", item.sidecarErr.Error()+". Replace the existing sidecar with these edits?", func(yes bool) {
			if yes && e.current == item && !e.locked {
				e.saveSidecar(item)
			}
		}))
		return
	}
	e.saveSidecar(item)
}

func (e *editor) saveSidecar(item *entry) {
	photo, settings, cal := item.photo, item.settings, e.cal
	photo.ProjectDirectory = e.project
	e.setLocked(true)
	e.submit(func(ctx context.Context) {
		err := photo.Save(ctx, cal, settings)
		e.post(ctx, func() {
			e.finishJob()
			e.setLocked(false)
			if err != nil {
				e.status.Set(err.Error())
				return
			}
			item.dirty, item.sidecarErr = false, nil
			item.status = "Edits saved"
			e.status.Set("Saved edits for " + filepath.Base(photo.Path))
			e.refreshRows()
		})
	})
}

func (e *editor) setProject(path string) {
	if e.locked || e.project == path {
		return
	}
	e.project = path
	for _, item := range e.files {
		item.photo.ProjectDirectory = path
		item.sidecarErr = nil
		if !item.dirty {
			item.opened = false
			item.settings = studio.Defaults()
			item.undo, item.redo = nil, nil
		}
	}
	if e.current != nil {
		e.render(false, false)
	} else if path != "" {
		e.status.Set("Project sidecars: " + path)
	} else {
		e.status.Set("Sidecars are stored beside source files.")
	}
}

func (e *editor) openDirectory(path string) {
	if e.locked || path == "" {
		return
	}
	e.setLocked(true)
	e.submit(func(ctx context.Context) {
		children, err := os.ReadDir(path)
		var paths []string
		for _, child := range children {
			if ctx.Err() != nil {
				return
			}
			name := child.Name()
			if child.Type().IsRegular() && !strings.HasSuffix(name, ".rawstudio.yaml") && !strings.HasSuffix(name, ".metadata.json") {
				paths = append(paths, filepath.Join(path, name))
			}
		}
		var entries []*entry
		if err == nil {
			entries = probeEntries(ctx, paths)
		}
		e.post(ctx, func() {
			e.finishJob()
			e.setLocked(false)
			switch {
			case err != nil:
				e.status.Set(err.Error())
			case len(paths) == 0:
				e.status.Set("No source files found in this folder.")
			default:
				e.addEntries(entries)
			}
		})
	})
}

func probeEntries(ctx context.Context, paths []string) []*entry {
	var entries []*entry
	for _, path := range paths {
		if ctx.Err() != nil {
			return entries
		}
		photo, err := studio.Probe(ctx, path)
		item := &entry{path: path, photo: photo, status: "Ready to open", settings: studio.Defaults()}
		if errors.Is(err, rawdecode.ErrUnsupportedFormat) {
			item.status = "Unsupported"
		} else if err != nil {
			item.status = err.Error()
		}
		entries = append(entries, item)
	}
	return entries
}

func (e *editor) openMany(paths []string) {
	if e.locked || len(paths) == 0 {
		return
	}
	e.setLocked(true)
	e.status.Set(fmt.Sprintf("Inspecting %d files", len(paths)))
	e.submit(func(ctx context.Context) {
		items := probeEntries(ctx, paths)
		e.post(ctx, func() {
			e.finishJob()
			e.setLocked(false)
			e.addEntries(items)
		})
	})
}

func (e *editor) loadCalibration(path string) {
	if e.locked || path == "" {
		return
	}
	e.setLocked(true)
	e.submit(func(ctx context.Context) {
		cal, err := studio.ReadCalibration(path)
		e.post(ctx, func() {
			e.finishJob()
			e.setLocked(false)
			if err != nil {
				e.status.Set(err.Error())
				return
			}
			e.cal = cal
			e.updateCalibration()
			for _, item := range e.files {
				if item.dirty && item.photo.RGB == "" {
					item.status = "Calibration changed"
					continue
				}
				item.opened = false
				item.sidecarErr = nil
				item.settings = studio.Defaults()
				item.undo, item.redo = nil, nil
			}
			e.clearPreview()
			e.render(false, false)
			e.refreshRows()
		})
	})
}

func (e *editor) updateCalibration() {
	if e.cal == nil {
		e.calibration.Set("RAW calibration: select a verified capture calibration")
		return
	}
	e.calibration.Set(fmt.Sprintf("RAW calibration: %s · %s %s · ISO %d · %s", e.cal.ID, e.cal.Make, e.cal.Model, e.cal.ISO, e.cal.Provenance))
}

func (e *editor) loadPreset(path string) {
	if e.locked || e.current == nil || !e.current.opened || path == "" {
		return
	}
	e.setLocked(true)
	e.submit(func(ctx context.Context) {
		preset, err := studio.ReadPreset(path)
		e.post(ctx, func() {
			e.finishJob()
			e.setLocked(false)
			if err != nil {
				e.status.Set(err.Error())
				return
			}
			e.applyPreset(preset)
		})
	})
}

func (e *editor) export(all bool, options studio.ExportOptions) {
	targets := e.selectedFiles()
	if all {
		targets = e.files
	}
	e.exportEntries(targets, options)
}

func (e *editor) exportEntries(targets []*entry, options studio.ExportOptions) {
	if e.locked {
		return
	}
	if len(targets) == 0 {
		e.status.Set("No files to export.")
		return
	}
	targets = slices.Clone(targets)
	e.exportID++
	exportID := e.exportID
	e.exporting = targets
	e.failedExports = nil
	e.batchLog = nil
	snapshots := make([]entry, len(targets))
	paths := make([]string, len(targets))
	for i, item := range targets {
		snapshots[i] = *item
		paths[i] = item.path
		item.status = "Queued for export"
	}
	e.setLocked(true)
	e.status.Set("Exporting. Original metadata is recorded in a companion file where available.")
	e.refreshRows()
	cal, project := e.cal, e.project
	e.submit(func(ctx context.Context) {
		preflight := options.Preflight(paths)
		failed := 0
		for i, snapshot := range snapshots {
			if ctx.Err() != nil {
				return
			}
			item := targets[i]
			err := preflight[i]
			if err == nil && !snapshot.opened {
				snapshot.photo, err = studio.Open(ctx, snapshot.path)
				snapshot.photo.ProjectDirectory = project
				snapshot.photo.RawWorkingBytes = e.rawWorkingBytes
				if err == nil && !snapshot.dirty {
					settings, readErr := snapshot.photo.Sidecar(cal)
					switch {
					case readErr == nil:
						snapshot.settings = settings
					case !errors.Is(readErr, os.ErrNotExist):
						err = readErr
					}
				}
			} else if err == nil && !snapshot.dirty {
				err = snapshot.sidecarErr
			}
			var path string
			if err == nil {
				path, err = snapshot.photo.Export(ctx, cal, snapshot.settings, options, func(stage string) {
					e.post(ctx, func() {
						item.status = stage
						e.addBatchLog(item, stage)
						e.status.Set(fmt.Sprintf("Export %d of %d · %s", i+1, len(snapshots), stage))
						e.refreshRows()
					})
				})
			}
			if err != nil {
				failed++
			}
			completion := ctx
			if err == nil {
				// A published file stays successful if the rest of the batch is cancelled.
				completion = e.ctx
			}
			e.post(completion, func() {
				if e.exportID != exportID {
					return
				}
				item.status = "Exported " + filepath.Base(path)
				if err != nil {
					item.status = err.Error()
					e.failedExports = append(e.failedExports, item)
				} else {
					e.failedExports = slices.DeleteFunc(e.failedExports, func(failed *entry) bool { return failed == item })
				}
				e.addBatchLog(item, item.status)
				e.refreshRows()
			})
		}
		e.post(ctx, func() {
			e.finishJob()
			e.exporting = nil
			e.setLocked(false)
			e.status.Set(fmt.Sprintf("Export finished · %d saved · %d failed", len(snapshots)-failed, failed))
		})
	})
}

func (e *editor) addBatchLog(item *entry, message string) {
	if len(e.batchLog) == 500 {
		e.batchLog = e.batchLog[1:]
	}
	e.batchLog = append(e.batchLog, filepath.Base(item.path)+": "+message)
}

func (e *editor) showBatchLog() {
	if len(e.batchLog) == 0 {
		e.status.Set("No export activity to show.")
		return
	}
	e.app.ShowError("Batch log", e.app.ShowDialog("Batch log",
		yui.Box(yui.BoxStyle{Width: 760, Height: 320}, yui.List(yui.NewValue(slices.Clone(e.batchLog)), yui.NewValue(-1), 26, nil)),
		nil, yui.DialogAction{Label: "Close", Default: true}))
}
