package main

import (
	"context"
	"image"
	"path/filepath"
	"slices"

	"github.com/archeopternix/go-rawstudio/internal/studio"
	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/goyui/media"
)

type previewKey struct {
	hash                string
	calibration         *studio.Calibration
	exposure            float64
	recover, linearClip bool
	whiteBalance        studio.RawWhiteBalance
}

type cachedPreview struct {
	key   previewKey
	base  studio.Base
	bytes int
}

// Only the render worker accesses the cache. Exact renders stay out of it.
type previewCache struct {
	entries []cachedPreview
	bytes   int
}

func (c *previewCache) develop(ctx context.Context, photo studio.Photo, cal *studio.Calibration, s studio.Settings, exact bool) (studio.Base, error) {
	if exact {
		return photo.Develop(ctx, cal, s, true)
	}
	if err := photo.CheckSource(); err != nil {
		return studio.Base{}, err
	}
	key := previewKey{hash: photo.Identity.SHA256}
	if photo.RGB == "" {
		key.calibration, key.exposure, key.recover = cal, s.RawExposure, s.Recover
		key.linearClip, key.whiteBalance = s.LinearClip, s.RawWB
	}
	for i, entry := range c.entries {
		if entry.key == key {
			copy(c.entries[1:i+1], c.entries[:i])
			c.entries[0] = entry
			return entry.base, ctx.Err()
		}
	}
	base, err := photo.Develop(ctx, cal, s, false)
	if err != nil {
		return base, err
	}
	size := base.Image.Bounds()
	bytes := size.Dx() * size.Dy() * 8
	const budget = 64 << 20
	for len(c.entries) > 0 && c.bytes+bytes > budget {
		last := len(c.entries) - 1
		c.bytes -= c.entries[last].bytes
		c.entries = slices.Delete(c.entries, last, last+1)
	}
	if bytes <= budget {
		c.entries = slices.Insert(c.entries, 0, cachedPreview{key, base, bytes})
		c.bytes += bytes
	}
	return base, nil
}

func (e *editor) rememberThumbnail(item *entry, thumbnail image.Image) {
	if i := slices.Index(e.thumbnailOrder, item); i >= 0 {
		e.thumbnailOrder = slices.Delete(e.thumbnailOrder, i, i+1)
	}
	e.thumbnailOrder = append(e.thumbnailOrder, item)
	e.thumbnails[item] = thumbnail
	if len(e.thumbnailOrder) > 32 {
		delete(e.thumbnails, e.thumbnailOrder[0])
		e.thumbnailOrder = slices.Delete(e.thumbnailOrder, 0, 1)
	}
	e.refreshFilmstrip()
}

func (e *editor) refreshFilmstrip() {
	if len(e.files) == 0 {
		return
	}
	const visible = 9
	first := max(0, min(e.selection.Get()-visible/2, len(e.files)-visible))
	var items []yui.Component
	for i := first; i < min(first+visible, len(e.files)); i++ {
		item := e.files[i]
		label := filepath.Base(item.path)
		selectPhoto := func() { e.chooseFile(i, yui.SelectOnly) }
		if img := e.thumbnails[item]; img != nil {
			items = append(items, media.Thumbnail(img, label, 66, selectPhoto))
		} else {
			items = append(items, yui.Button(label).Small().OnClick(selectPhoto))
		}
	}
	e.replace(e.filmstrip, yui.ScrollContent(yui.Row().Gap(8).Children(items...), true, nil))
}
