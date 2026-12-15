package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os"
	"path/filepath"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/goyui/media"
	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/widget"
)

type windowPreferences struct {
	Width, Height int
	Split         float32
}

func windowSettings(path string) (windowPreferences, string) {
	prefs := windowPreferences{1320, 900, .7}
	if path == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return prefs, ""
		}
		path = filepath.Join(config, "GoRAW Studio", "window.json")
	}
	if saved, err := readWindow(path); err == nil {
		prefs = saved
	}
	return prefs, path
}

func readWindow(path string) (windowPreferences, error) {
	var prefs windowPreferences
	file, err := os.Open(path)
	if err != nil {
		return prefs, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return prefs, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return prefs, errors.New("invalid window preferences file")
	}
	decoder := json.NewDecoder(io.LimitReader(file, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&prefs); err != nil {
		return prefs, err
	}
	if decoder.Decode(new(any)) != io.EOF ||
		prefs.Width < 920 || prefs.Width > 8192 || prefs.Height < 680 || prefs.Height > 8192 ||
		prefs.Split < .2 || prefs.Split > .85 {
		return prefs, errors.New("invalid window preferences")
	}
	return prefs, nil
}

func saveWindow(path string, prefs windowPreferences) error {
	if path == "" {
		return nil
	}
	if _, err := readWindow(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("cannot replace %s: %w", path, err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "window-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(prefs)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

type shortcutView struct {
	widget.Widget
	commands map[event.Key]func()
}

func (v shortcutView) Bounds() geometry.Rect {
	if bounded, ok := v.Widget.(interface{ Bounds() geometry.Rect }); ok {
		return bounded.Bounds()
	}
	return geometry.Rect{}
}

func (v shortcutView) SetBounds(bounds geometry.Rect) {
	if bounded, ok := v.Widget.(interface{ SetBounds(geometry.Rect) }); ok {
		bounded.SetBounds(bounds)
	}
}

func (v shortcutView) Mount(ctx widget.Context) {
	if child, ok := v.Widget.(widget.Lifecycle); ok {
		child.Mount(ctx)
	}
}

func (v shortcutView) Unmount() {
	if child, ok := v.Widget.(widget.Lifecycle); ok {
		child.Unmount()
	}
}

func (v shortcutView) Event(ctx widget.Context, ev event.Event) bool {
	if key, ok := ev.(*event.KeyEvent); ok && key.KeyType == event.KeyPress && key.Modifiers().IsCtrl() {
		if command := v.commands[key.Key]; command != nil {
			command()
			return true
		}
	}
	return v.Widget.Event(ctx, ev)
}

func (e *editor) actualPixels() {
	if e.locked || e.current == nil {
		return
	}
	if !e.sourceFull {
		e.inspectNext = true
		e.render(true, false)
		return
	}
	e.showPixels(e.source.Get())
}

func (e *editor) showPixels(img image.Image) {
	if img == nil {
		return
	}
	e.alternate = true
	view := e.view.Get()
	x, y := yui.NewValue(view.PanX), yui.NewValue(view.PanY)
	viewport := yui.Native(func() widget.Widget { return &pixelView{src: img, x: x, y: y} })
	e.replace(e.canvas, yui.Column().Gap(8).Children(yui.Text("Actual pixels (1:1)").Bold(), viewport,
		yui.Slider("Horizontal pan", -1, 1, .05, x, nil), yui.Slider("Vertical pan", -1, 1, .05, y, nil),
		yui.Button("Fit image").OnClick(e.fit)))
}

func (e *editor) fit() {
	if !e.locked {
		e.view.Set(media.ImageView{Zoom: 1})
		e.showViewer()
	}
}

type pixelView struct {
	widget.WidgetBase
	src          image.Image
	x, y         yui.Value[float32]
	stopX, stopY func()
	tile         *image.RGBA
	region       image.Rectangle
}

func (*pixelView) Event(widget.Context, event.Event) bool { return false }
func (*pixelView) Children() []widget.Widget              { return nil }

func (w *pixelView) Mount(ctx widget.Context) {
	invalidate := func(float32) { w.SetNeedsRedraw(true); ctx.Invalidate() }
	w.stopX, w.stopY = w.x.SubscribeForever(invalidate), w.y.SubscribeForever(invalidate)
}

func (w *pixelView) Unmount() {
	w.stopX()
	w.stopY()
}

func (w *pixelView) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	width := float32(640)
	if c.HasBoundedWidth() {
		width = c.MaxWidth
	}
	size := c.Constrain(geometry.Sz(width, 380))
	w.SetBounds(geometry.FromPointSize(w.Bounds().Min, size))
	return size
}

func (w *pixelView) Draw(_ widget.Context, canvas widget.Canvas) {
	viewport := w.Bounds()
	bounds := w.src.Bounds()
	width, height := min(int(viewport.Width()), bounds.Dx()), min(int(viewport.Height()), bounds.Dy())
	if width <= 0 || height <= 0 {
		return
	}
	left := bounds.Min.X + int(float32(bounds.Dx()-width)*(w.x.Get()+1)/2)
	top := bounds.Min.Y + int(float32(bounds.Dy()-height)*(w.y.Get()+1)/2)
	region := image.Rect(left, top, left+width, top+height)
	if region != w.region {
		w.tile = image.NewRGBA(image.Rect(0, 0, width, height))
		draw.Draw(w.tile, w.tile.Bounds(), w.src, region.Min, draw.Src)
		w.region = region
	}
	canvas.PushClip(viewport)
	canvas.DrawImage(w.tile, viewport.Center().Sub(geometry.Pt(float32(width)/2, float32(height)/2)))
	canvas.PopClip()
}
