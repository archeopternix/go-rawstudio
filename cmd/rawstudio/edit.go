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
	slider := func(label, key string, low, high, value float64, change func(*studio.Settings, float64)) {
		signal := yui.NewValue(float32(value))
		group = append(group, yui.TextFunc(func() string { return fmt.Sprintf("%s  %.2f", label, signal.Get()) }, yui.Observe(signal)),
			yui.Slider(label, float32(low), float32(high), .05, signal, func(next float32) {
				e.change(key, func(s *studio.Settings) { change(s, float64(next)) })
			}),
			yui.Button("Reset "+label).Small().OnClick(func() {
				signal.Set(0)
				e.change("", func(s *studio.Settings) { change(s, 0) })
			}))
	}
	if item.photo.RGB == "" {
		slider("RAW exposure (EV)", "raw", -3, 3, settings.RawExposure, func(s *studio.Settings, n float64) { s.RawExposure = n })
		group = append(group, e.checkbox("Highlight recovery", settings.Recover, func(s *studio.Settings, value bool) { s.Recover = value }))
	}
	for _, spec := range []struct {
		name, id string
		min, max float64
	}{
		{"RGB exposure (EV)", "exposure", -3, 3}, {"Contrast", "contrast", -1, 1}, {"Saturation", "saturation", -1, 1},
		{"Color cast correction", "color_cast", 0, 0}, {"Film fade correction", "film_fade", 0, 0},
		{"Auto levels", "auto_levels", 0, 0}, {"Output sharpen", "sharpen", 0, 0},
	} {
		amount, enabled := 0.0, spec.min != spec.max
		for _, adjustment := range settings.Filters {
			if adjustment.Type == spec.id {
				amount, enabled = adjustment.Amount, adjustment.Enabled
			}
		}
		if spec.min != spec.max {
			slider(spec.name, spec.id, spec.min, spec.max, amount, func(s *studio.Settings, value float64) {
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
	}))
	e.replace(e.controls, yui.Column().Gap(7).Children(group...))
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
	if next.RawExposure == item.settings.RawExposure && next.Recover == item.settings.Recover &&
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
			e.status.Set("Saved " + filepath.Base(photo.Path) + ".rawstudio.yaml")
			e.refreshRows()
		})
	})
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
		e.post(ctx, func() {
			e.finishJob()
			e.setLocked(false)
			switch {
			case err != nil:
				e.status.Set(err.Error())
			case len(paths) == 0:
				e.status.Set("No source files found in this folder.")
			default:
				e.add(paths)
			}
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
	if e.locked || e.current == nil {
		return
	}
	targets := e.selectedFiles()
	if all {
		targets = slices.Clone(e.files)
	}
	if len(targets) == 0 {
		e.status.Set("Select one or more files to export.")
		return
	}
	e.exporting = targets
	snapshots := make([]entry, len(targets))
	for i, item := range targets {
		snapshots[i] = *item
		item.status = "Queued for export"
	}
	e.setLocked(true)
	e.status.Set("Exporting. Original metadata is recorded in a companion file where available.")
	e.refreshRows()
	cal := e.cal
	e.submit(func(ctx context.Context) {
		failed := 0
		for i, snapshot := range snapshots {
			if ctx.Err() != nil {
				return
			}
			item := targets[i]
			err := snapshot.sidecarErr
			if !snapshot.opened {
				snapshot.photo, err = studio.Open(ctx, snapshot.path)
				if err == nil && !snapshot.dirty {
					settings, readErr := snapshot.photo.Sidecar(cal)
					switch {
					case readErr == nil:
						snapshot.settings = settings
					case !errors.Is(readErr, os.ErrNotExist):
						err = readErr
					}
				}
			} else if snapshot.dirty {
				err = nil
			}
			var path string
			if err == nil {
				path, err = snapshot.photo.Export(ctx, cal, snapshot.settings, options, func(stage string) {
					e.post(ctx, func() {
						item.status = stage
						e.refreshRows()
					})
				})
			}
			if err != nil {
				failed++
			}
			e.post(ctx, func() {
				item.status = "Exported " + filepath.Base(path)
				if err != nil {
					item.status = err.Error()
				}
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
