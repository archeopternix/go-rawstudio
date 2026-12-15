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

	filters "github.com/archeopternix/go-photofilters"
	rawdecode "github.com/archeopternix/go-rawdecode"
	"github.com/archeopternix/go-rawstudio/internal/studio"
	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/goyui/media"
)

type entry struct {
	path, status string
	photo        studio.Photo
	settings     studio.Settings
	undo, redo   []studio.Settings
	opened       bool
	dirty        bool
	sidecarErr   error
}

type task struct {
	ctx context.Context
	run func(context.Context)
}

type editor struct {
	app    *yui.App
	ctx    context.Context
	cancel context.CancelFunc
	tasks  chan task
	active context.CancelFunc

	files           []*entry
	current         *entry
	selected        map[int]bool
	anchor          int
	exporting       []*entry
	cal             *studio.Calibration
	base            studio.Base
	rawEV           float64
	recover         bool
	exact           bool
	locked, closing bool
	lastSlider      string
	lastDrag        time.Time
	clipboard       *studio.Settings

	available                    yui.Value[bool]
	status, details, calibration yui.Value[string]
	rows                         yui.Value[[]string]
	selection                    yui.Value[int]
	source                       yui.Value[image.Image]
	view                         yui.Value[media.ImageView]
	hist                         [3]yui.Value[[256]uint64]
	canvas, controls             *yui.Region
	viewer                       yui.Component
	alternate                    bool
}

func desktop(parent context.Context, calibration *studio.Calibration, options studio.ExportOptions, initial []string) error {
	ctx, stop := context.WithCancel(parent)
	app := yui.NewDesktop("GoRAW Studio", 1320, 900, 920, 680)
	e := &editor{
		app: app, ctx: ctx, cancel: stop, cal: calibration, tasks: make(chan task, 1),
		selected: make(map[int]bool), anchor: -1,
		available: yui.NewValue(true), status: yui.NewValue("Open a RAW, JPEG or PNG file."),
		details: yui.NewValue(""), calibration: yui.NewValue(""), rows: yui.NewValue([]string(nil)), selection: yui.NewValue(-1),
		source: yui.NewValue[image.Image](nil), view: yui.NewValue(media.ImageView{Zoom: 1}),
		controls: yui.NewRegion(yui.Text("Open an image to edit")),
	}
	e.viewer = media.ImageViewer(e.source, "Image", e.view, nil)
	e.canvas = yui.NewRegion(e.viewer)
	var histograms []yui.Component
	for i, label := range []string{"Red histogram", "Green histogram", "Blue histogram"} {
		e.hist[i] = yui.NewValue([256]uint64{})
		histograms = append(histograms, media.Histogram(label, e.hist[i]))
	}
	e.updateCalibration()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-e.tasks:
				if job.ctx.Err() == nil {
					job.run(job.ctx)
				}
			}
		}
	}()
	defer func() { stop(); <-done }()

	input, directory, cal, preset := yui.NewValue(""), yui.NewValue(""), yui.NewValue(""), yui.NewValue("")
	destination, suffix := yui.NewValue(options.Directory), yui.NewValue(options.Suffix)
	jpeg, privacy, quality := yui.NewValue(options.JPEG), yui.NewValue(options.Private), yui.NewValue(options.Quality)
	maxEdge := yui.NewValue(options.MaxEdge)
	open := yui.FilePicker(app, "Open file", input)
	unregister := open.AcceptWindowDrops(func() bool { return !e.locked })
	defer unregister()
	defer input.SubscribeForever(func(path string) {
		if path != "" {
			e.openFile(path)
			input.Set("")
		}
	})()
	defer directory.SubscribeForever(e.openDirectory)()
	defer cal.SubscribeForever(e.loadCalibration)()
	defer preset.SubscribeForever(e.loadPreset)()
	export := func(all bool) {
		e.export(all, studio.ExportOptions{Directory: destination.Get(), Suffix: suffix.Get(), JPEG: jpeg.Get(), Private: privacy.Get(), Quality: quality.Get(), MaxEdge: maxEdge.Get()})
	}
	presets := builtinPresets()
	names := make([]string, len(presets))
	for i, preset := range presets {
		names[i] = preset.name
	}
	presetIndex := yui.NewValue(-1)
	files := yui.Row().Gap(8).Children(open.Button().EnabledWhen(e.available),
		yui.DirectoryPicker(app, "Open folder", directory).Button().EnabledWhen(e.available),
		yui.FilePicker(app, "Load calibration", cal, ".json").Button().EnabledWhen(e.available),
		yui.FilePicker(app, "Load preset", preset, ".json", ".yaml").Button().EnabledWhen(e.available),
		yui.Button("Save edits").OnClick(e.save).EnabledWhen(e.available),
		yui.Button("Cancel job").OnClick(e.cancelJob))
	actions := yui.Row().Gap(8).Children(
		yui.Button("Undo").OnClick(func() { e.history(false) }).EnabledWhen(e.available),
		yui.Button("Redo").OnClick(func() { e.history(true) }).EnabledWhen(e.available),
		yui.Button("Copy edits").OnClick(e.copyEdits).EnabledWhen(e.available),
		yui.Button("Paste edits").OnClick(e.pasteEdits).EnabledWhen(e.available),
		yui.Button("Compare").OnClick(e.compare).EnabledWhen(e.available),
		yui.Button("Crop").OnClick(e.crop).EnabledWhen(e.available),
		yui.Button("Exact preview").OnClick(func() { e.render(true, false) }).EnabledWhen(e.available),
		yui.Button("Fast preview").OnClick(func() { e.render(false, false) }).EnabledWhen(e.available))
	presetBar := yui.Row().Gap(8).Children(yui.Dropdown("Development preset", names, presetIndex),
		yui.Button("Apply to selection").EnabledWhen(e.available).OnClick(func() {
			if i := presetIndex.Get(); i >= 0 && i < len(presets) {
				e.applyPreset(presets[i].settings())
			}
		}))
	output := yui.Row().Gap(8).Children(yui.DirectoryPicker(app, "Output folder", destination).Button().EnabledWhen(e.available),
		yui.TextField("Filename suffix").Bind(suffix),
		yui.Checkbox("JPEG", jpeg), yui.IntegerField("JPEG quality", quality, 1, 100, nil), yui.Checkbox("Private metadata", privacy),
		yui.IntegerField("Max edge (px, 0 for native)", maxEdge, 0, 25_000_000, nil))
	exportButtons := yui.Row().Gap(8).Children(
		yui.Button("Export selection").OnClick(func() { export(false) }).EnabledWhen(e.available),
		yui.Button("Export all").OnClick(func() { export(true) }).EnabledWhen(e.available))
	content := yui.Box(yui.BoxStyle{Height: 515}, yui.Split(e.canvas,
		yui.Scroll().Gap(10).Children(e.controls, yui.Collapsible("RGB histogram", yui.NewValue(true),
			yui.Column().Gap(5).Children(histograms...), nil)), 420, 270, yui.NewValue(float32(.7))))
	fileList := yui.Box(yui.BoxStyle{Height: 108}, yui.ListWithSelection(e.rows, e.selection, 27, yui.ViewSelection[int]{
		Contains: func(i int) bool { return e.selected[i] },
		Choose:   e.chooseFile,
	}))
	window := yui.Window("GoRAW Studio").Size(1320, 940).OnClose(e.closeGuard).Children(yui.Scroll().Padding(12).Gap(8).Children(
		files, actions, presetBar, yui.BoundLabel(e.calibration), yui.BoundLabel(e.details), content, fileList, output, exportButtons, yui.StatusBar(e.status)))
	if len(initial) > 0 {
		if err := app.Post(ctx, func() { e.add(initial) }); err != nil {
			return err
		}
	}
	return app.RunWindow(window)
}

func (e *editor) submit(run func(context.Context)) {
	if e.active != nil {
		e.active()
	}
	ctx, cancel := context.WithCancel(e.ctx)
	e.active = cancel
	select {
	case <-e.tasks:
	default:
	}
	e.tasks <- task{ctx, run}
}

func (e *editor) post(ctx context.Context, fn func()) {
	_ = e.app.Post(ctx, func() {
		if ctx.Err() == nil {
			fn()
		}
	})
}

func (e *editor) setLocked(locked bool) {
	e.locked = locked
	e.available.Set(!locked)
}

func (e *editor) finishJob() {
	if e.active != nil {
		e.active()
		e.active = nil
	}
}

func (e *editor) cancelJob() {
	if e.active == nil {
		return
	}
	e.finishJob()
	if e.current != nil && e.current.status == "Rendering" {
		e.current.status = "Preview cancelled"
	}
	for _, entry := range e.exporting {
		switch entry.status {
		case "Queued for export", "Decoding and developing", "Filtering", "Encoding":
			entry.status = "Export cancelled"
		}
	}
	e.exporting = nil
	e.setLocked(false)
	e.status.Set("Job cancelled.")
	e.refreshRows()
}

func (e *editor) closeGuard() bool {
	if e.closing {
		e.cancel()
		return true
	}
	for _, item := range e.files {
		if item.dirty {
			e.app.ShowError("Close window", e.app.Confirm("Unsaved edits", "Close and discard unsaved edits?", func(yes bool) {
				if yes {
					e.closing = true
					e.app.Close()
				}
			}))
			return false
		}
	}
	e.cancel()
	return true
}

func (e *editor) add(paths []string) {
	if e.locked {
		return
	}
	first := len(e.files)
	for _, path := range paths {
		path, err := filepath.Abs(path)
		if err != nil {
			e.status.Set(err.Error())
			continue
		}
		if !slices.ContainsFunc(e.files, func(item *entry) bool { return strings.EqualFold(item.path, path) }) {
			e.files = append(e.files, &entry{path: path, status: "Queued", settings: studio.Defaults()})
		}
	}
	e.refreshRows()
	if len(e.files) > first {
		e.chooseFile(first, yui.SelectOnly)
	}
}

func (e *editor) openFile(path string) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		e.status.Set(err.Error())
		return
	}
	for i, item := range e.files {
		if strings.EqualFold(item.path, absolute) {
			item.opened = false
			item.sidecarErr = nil
			if item == e.current {
				e.clearPreview()
				e.render(false, false)
			} else {
				e.chooseFile(i, yui.SelectOnly)
			}
			return
		}
	}
	e.add([]string{absolute})
}

func (e *editor) chooseFile(index int, action yui.SelectionAction) {
	if e.locked || index < 0 || index >= len(e.files) {
		return
	}
	switch {
	case action == yui.SelectToggle:
		e.selected[index] = !e.selected[index]
		e.anchor = index
	case action == yui.SelectRange && e.anchor >= 0:
		clear(e.selected)
		for i := min(e.anchor, index); i <= max(e.anchor, index); i++ {
			e.selected[i] = true
		}
	default:
		clear(e.selected)
		e.selected[index], e.anchor = true, index
	}
	e.selection.Set(index)
	if e.current == e.files[index] {
		return
	}
	if e.current != nil && e.current.status == "Rendering" {
		e.current.status = "Queued"
	}
	e.current = e.files[index]
	e.lastSlider = ""
	e.clearPreview()
	e.updateControls()
	e.render(false, false)
}

func (e *editor) refreshRows() {
	rows := make([]string, len(e.files))
	for i, item := range e.files {
		dirty := ""
		if item.dirty {
			dirty = " • unsaved"
		}
		rows[i] = fmt.Sprintf("%s  —  %s%s", filepath.Base(item.path), item.status, dirty)
	}
	e.rows.Set(rows)
}

func (e *editor) clearPreview() {
	e.base = studio.Base{}
	e.source.Set(nil)
	for _, histogram := range e.hist {
		histogram.Set([256]uint64{})
	}
	e.showViewer()
}

func (e *editor) replace(region *yui.Region, child yui.Component) {
	if err := region.Replace(child); err != nil {
		e.status.Set(err.Error())
	}
}

func (e *editor) render(exact, debounce bool) {
	item := e.current
	if e.locked || item == nil {
		return
	}
	e.showViewer()
	snapshot, cal, base := *item, e.cal, e.base
	wasOpened := snapshot.opened
	if base.Embedded || snapshot.settings.RawExposure != e.rawEV || snapshot.settings.Recover != e.recover || exact != e.exact {
		base = studio.Base{}
	}
	item.status = "Rendering"
	e.status.Set("Rendering " + filepath.Base(item.path))
	e.refreshRows()
	e.submit(func(ctx context.Context) {
		if debounce {
			timer := time.NewTimer(150 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		var openErr error
		if !snapshot.opened {
			snapshot.photo, openErr = studio.Open(ctx, snapshot.path)
			if openErr == nil {
				snapshot.opened = true
				if !snapshot.dirty {
					loaded, err := snapshot.photo.Sidecar(cal)
					if err == nil {
						snapshot.settings = loaded
					} else if !errors.Is(err, os.ErrNotExist) {
						snapshot.sidecarErr = err
					}
				}
			}
		}
		if openErr != nil {
			e.post(ctx, func() { e.renderFailed(item, snapshot, openErr) })
			return
		}
		if base.Image == nil {
			var err error
			base, err = snapshot.photo.Develop(ctx, cal, snapshot.settings, exact)
			if err != nil {
				e.post(ctx, func() {
					if base.Embedded {
						e.source.Set(base.Image)
					}
					e.renderFailed(item, snapshot, err)
					if base.Embedded {
						item.status = "Embedded JPEG preview only"
						e.status.Set(item.status + " — " + err.Error())
						e.refreshRows()
					}
				})
				return
			}
		}
		img, diagnostics, err := studio.Render(ctx, base, snapshot.settings)
		var analysis filters.Analysis
		if err == nil {
			analysis, err = filters.Analyze(ctx, img)
		}
		if err != nil {
			e.post(ctx, func() { e.renderFailed(item, snapshot, err) })
			return
		}
		// Exact review retains the full result for inspecting fine detail.
		size, warnings := img.Bounds().Size(), base.Warnings
		if exact {
			base = studio.Base{}
		}
		e.post(ctx, func() {
			e.finishJob()
			*item = snapshot
			e.base, e.exact = base, exact
			e.rawEV, e.recover = item.settings.RawExposure, item.settings.Recover
			item.status = "Ready"
			mode := "Fast preview"
			if exact {
				mode = "Exact preview"
			}
			message := []string{fmt.Sprintf("%s · %d × %d", mode, size.X, size.Y)}
			message = append(message, warnings...)
			for _, step := range diagnostics {
				if step.Confidence != nil {
					message = append(message, fmt.Sprintf("%s confidence %.0f%%", step.Filter, 100*(*step.Confidence)))
				}
				message = append(message, step.Warnings...)
			}
			if item.sidecarErr != nil {
				message = append(message, item.sidecarErr.Error())
			}
			e.status.Set(strings.Join(message, " · "))
			e.source.Set(img)
			for i, signal := range e.hist {
				var bins [256]uint64
				for j, count := range analysis.Channels[i] {
					bins[j] = uint64(count)
				}
				signal.Set(bins)
			}
			e.showDetails(item)
			if !wasOpened || (!snapshot.dirty && !debounce) {
				e.updateControls()
			}
			e.refreshRows()
		})
	})
}

func (e *editor) renderFailed(item *entry, snapshot entry, err error) {
	e.finishJob()
	*item = snapshot
	item.status = "Error"
	if errors.Is(err, rawdecode.ErrUnsupportedFormat) {
		item.status = "Unsupported"
	}
	e.status.Set(err.Error())
	e.showDetails(item)
	e.updateControls()
	e.refreshRows()
}

func (e *editor) showViewer() {
	if e.alternate {
		e.alternate = false
		e.replace(e.canvas, e.viewer)
	}
}

func (e *editor) showDetails(item *entry) {
	p := item.photo
	if p.RGB != "" {
		e.details.Set(filepath.Base(item.path) + " · " + strings.ToUpper(p.RGB) + " · sRGB")
		return
	}
	m, s := p.Info.Metadata, p.Info.Sensor
	e.details.Set(fmt.Sprintf("%s · %s %s · %s · ISO %d · %d-bit · %d × %d",
		filepath.Base(item.path), m.Make, m.Model, p.Info.Detection.Format, m.ISO, s.BitsPerSample, s.Width, s.Height))
}
