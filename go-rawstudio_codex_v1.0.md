# GoRAW Studio — Codex Implementation Specification

**Version:** 1.0 | **Target:** Windows-first desktop application | **Language:** English

## 1. Mission and scope

Build `github.com/archeopternix/go-rawstudio`, a lightweight, non-destructive RAW developer and photo restoration application. Prioritize Panasonic DMC-LX10/LX15 RW2 captures, including digitized slides. Support interactive development, reproducible presets, batch export and archival workflows. Keep all image algorithms in existing reusable libraries. Do not build a Lightroom-style catalog, cloud service, AI image generator or database in V1.

## 2. Mandatory dependencies and engineering rules

| Repository | Responsibility |
|---|---|
| [goyui](https://github.com/archeopternix/goyui) | Fluent desktop UI and media widgets |
| [go-rawdecode](https://github.com/archeopternix/go-rawdecode) | Content detection, metadata, Bayer samples, embedded JPEG |
| [go-rawdevelop](https://github.com/archeopternix/go-rawdevelop) | Sensor calibration, demosaicing, camera profiles, RAW development |
| [go-photofilters](https://github.com/archeopternix/go-photofilters) | Typed RGB filters and restoration pipeline |

`go-filters` was not accessible under that repository name; use `go-photofilters`. The latter imports as `filters`. Use Go 1.27.3 or later as required by the inspected RAW library documentation. Pin actual compatible dependency revisions after inspecting their go.mod files. Pure Go, CGO_ENABLED=0, no external image processing executables, Python, ORM, DI framework, reflection-driven configuration or global mutable singleton. Use concrete structs, context cancellation, wrapped errors and small cohesive functions. Prefer existing widgets and algorithms. Apply GPL-2.0-only to the combined distribution only after verifying all dependency and profile licenses; rawdevelop is GPL-2.0-only and photofilters is MIT according to their READMEs.

Before coding, inspect public declarations, examples, go.mod, LICENSE and relevant docs of all four repositories at pinned revisions. This specification uses README-confirmed APIs and proposed application-owned types; it is not a verified joint build. Do not invent upstream API signatures. Document any missing functionality and implement it in the appropriate upstream library, not as duplicated application logic.

## 3. Architecture

```mermaid
flowchart TD
  UI[GoYUI desktop] --> APP[Application controller]
  CLI[Optional CLI] --> APP
  APP --> PROC[Processing engine]
  APP --> STORE[Sidecars / presets / sessions]
  PROC --> DEC[rawdecode]
  DEC --> DEV[rawdevelop]
  DEV --> RGB[16-bit encoded sRGB NRGBA64]
  RGB --> FIL[photofilters]
  FIL --> PRE[Preview renderer]
  FIL --> EXP[Export encoder]
```

RAW decoding and development are separate operations. Developed JPEG/PNG inputs bypass RAW stages, after validating or converting their color space. Do not treat linear RGB as encoded sRGB. Maintain 16-bit RGB precision throughout development and filtering; reduce to 8 bits only for display or requested output. The current rawdevelop output is display-encoded sRGB, not a wide-gamut or scene-linear master. Preserve original RAW files for future development.

### Package layout

```text
go-rawstudio/
  cmd/rawstudio/main.go
  cmd/rawstudio-cli/main.go           # optional, shared engine
  internal/app/{controller,state}.go
  internal/ui/{window,editor,dialogs}.go
  internal/processing/{pipeline,preview,batch,cache}.go
  internal/project/{sidecar,preset,session}.go
  internal/export/{encode,metadata}.go
  assets/presets/
  docs/
  .vscode/launch.json
  AGENTS.md
  README.md
  LICENSE
  go.mod
  go.sum
  .gitignore
```

Avoid artificial layers; split files or packages only when responsibilities justify them. UI must never directly run expensive processing.

## 4. User interface

Single resizable window, system appearance using GoYUI's System/Compact profile where supported, light/dark mode following OS. Default layout: toolbar on top, central image viewer, right scrollable adjustment panels, bottom filmstrip and status bar. Use collapsible groups and adjustable split panes. Remember window geometry and panel sizes. No mandatory catalog import or separate editing modules.

```text
+-----------------------------------------------------------------------+
| File Edit View Presets Settings       Undo Redo Compare       Export |
+------------------------------------------------+----------------------+
|                                                | RGB Histogram        |
|                                                | Camera / EXIF         |
|           Image viewer / comparison           | RAW Development       |
|              Fit / 1:1 / pan                   | Color & Tone          |
|                                                | Film Restoration     |
|                                                | Geometry & Lens       |
|                                                | Detail & Sharpening   |
+------------------------------------------------+----------------------+
| [thumb 1] [thumb 2] [thumb 3] ...   selected / total                   |
+-----------------------------------------------------------------------+
| filename | dimensions | bit depth | rendering / warnings | progress  |
+-----------------------------------------------------------------------+
```

| Feature | Reuse GoYUI widget family |
|---|---|
| Files and drag/drop | FilePicker, DirectoryPicker, FileDrop |
| Image viewing / comparison | ImageViewer, ImageComparison |
| Filmstrip | Thumbnail, ImageGallery |
| Histogram and crop | Histogram, CropEditor |
| Adjustments | Slider, IntegerField, Dropdown, Checkbox, ColorAdjustment |
| Layout | SplitView, Collapsible, Row, Column, Scroll |
| Jobs | NewJob, JobActions, JobProgress, LogViewer |
| Feedback | Notification, Dialog, StatusBar |

Inspect media APIs before binding. Do not use GoYUI image adjustment functions as a second processing engine. If a widget internally transforms pixels, use it only for interaction or extend it to emit parameters. Every setting has a label, unit, current value, default reset and tooltip. Automatic filters expose enable/disable, manual overrides where supported, diagnostic confidence and warnings. Provide keyboard shortcuts for open, save sidecar, undo/redo, export, previous/next, fit, 100% and compare. Preserve pan/zoom when switching between comparable render revisions. Display the source embedded JPEG as a clearly labeled temporary preview; never confuse it with the developed baseline.

### File workflow

Open one or more files, or a selected directory (nonrecursive by default); content-probe each file. Show per-file status: ready, preview only, unsupported, rendering, modified, exported, error. Support multi-selection, copy/paste settings and apply preset to selection. Source files are read-only. Save means save edit settings; Export writes a new image. Warn about unsaved edits on close; use GoYUI close-veto support where available.

## 5. Processing engine contract

Proposed application-owned API (not upstream declarations):

```go
func (p *Processor) Open(ctx context.Context, path string) (*Photo, error)
func (p *Processor) Render(ctx context.Context, photo *Photo, settings Settings, quality RenderQuality) (*RenderResult, error)
func (p *Processor) Export(ctx context.Context, photo *Photo, settings Settings, options ExportOptions) error
```

`Photo` contains source identity, metadata, capability state and optional preview handle, not permanently resident full images. `Settings` is a typed immutable snapshot per job, containing development settings, ordered filter configs and referenced calibration IDs. `RenderResult` includes image, diagnostics, revision, effective settings and quality. Define a typed error classification for unsupported format, missing calibration, invalid parameters, cancellation, resource limit, decode error and export error. Preserve original error causes with `%w`.

### Verified integration seams

```go
sensor, err := rawdecode.DecodeFile(ctx, path, rawdecode.Options{})
if err != nil { return err }
developed, err := rawdevelop.Develop(ctx, sensor, developOptions)
if err != nil { return err }
result, err := pipeline.Apply(ctx, developed)
if err != nil { return err }
// Read result image and diagnostics using pinned PipelineResult declarations.
```

Use `rawdecode.DetectFile`, `ReadMetadataFile` and `DecodeFile` for progressive import. `Options{IncludePreview: true}` requests the embedded preview; inspect the pinned API for accessing it without unnecessary decoding. Use `rawdevelop.DevelopDetailed` for effective gains, transform, crop, clipping and warnings. Use `rawdevelop.ReadMatrixProfile`, `NewProfileSet`, `ImportRawTherapeeMatrices` for camera profile lifecycle as documented. Filter constructors take defaults or a complete typed config; use `Default…Config()` before overrides and `filters.NewPipeline(...)` to assemble ordered stages. Example constructors: `filters.NewBlackFrame()` and `filters.NewAutoLevels()`. Do not assume undocumented config field names.

## 6. RAW development controls and calibration

| Control | Current documented availability |
|---|---|
| Camera matrix, black/white levels | Supported; verified calibration required |
| Malvar / RCD demosaicing | Supported |
| As-shot / manual gains / neutral region WB | Supported |
| Kelvin and tint | Upstream extension required |
| Automatic WB | Unsupported currently; do not expose as functional |
| Exposure EV, fixed tone shoulder / linear clipping | Supported |
| Highlight recovery | Supported where sufficient native data exists |
| Active area and EXIF orientation | Supported |
| Flat-field and defect map | Supported |
| AMaZE, RAW noise reduction, lens distortion, chromatic aberration | Future work |

Critical: the LX10/LX15 reference captures lack decoder-provided white levels. Do not assume maximum code 4095 or infer a universal saturation value from bit depth. Require verified per-camera/capture calibration, validated against sensor mode and metadata. Fail clearly if missing or mismatched; allow embedded JPEG preview independently. Provide a calibration management dialog displaying provenance, camera model, sensor geometry, compatible capture modes, revision and validation status. Never silently substitute a generic camera matrix or arbitrary white level. Import only verified profiles and record upstream source revision and license. Consult [camera profiles](https://github.com/archeopternix/go-rawdevelop/blob/main/docs/camera-profiles.md) and [RW2 validation](https://github.com/archeopternix/go-rawdecode/blob/main/docs/rw2-format.md).

Use the library-defined sensor processing order; do not reimplement or reorder internal sensor algorithms. Avoid duplicate exposure correction between RAW and RGB unless the user explicitly enables a distinct post-development adjustment. Warn when RAW tone mapping has already clipped data that a later RGB filter cannot recover.

## 7. RGB filter integration

| Panel | Existing filters |
|---|---|
| Geometry | BlackFrame, Crop, Rotate, Flip, Straighten |
| Optics | Vignette |
| Restoration | WhiteBalance, ColorCast, FilmFade |
| Tone | AutoLevels, Exposure, Contrast, Gamma, Shadows, Highlights |
| Color | Saturation, Vibrance |
| Detail | Sharpen |

Construct a typed explicit mapping from persisted filter settings to constructors. Default manual-only filters to identity and automatic restoration to opt-in. Prefer one canonical order; serialize the actual order and enabled flags. Use `Analyze` for histogram, clipping and luminance diagnostics. Automatic suggestions may return unchanged images and warnings; do not force corrections under weak evidence. Store resolved automatic parameters when supported for reproducibility; otherwise record the algorithm version and input identity and disclose recomputation.

Recommended RGB order: detect frame without cropping; use its interior as vignette analysis region; correct vignette on original geometry; crop/straighten/rotate; film restoration and white balance/color cast; auto levels and tone; saturation/vibrance; resize if requested; output sharpening; encode. Do not accidentally apply both BlackFrame crop and a conflicting explicit crop. Define coordinate transforms for preview versus full-resolution crop and orientation. Use source-space coordinates where calibration requires them. Use `LinearSRGBToSRGB` only for actually linear input. Filter operations already handle linear-light corrections internally.

## 8. Slide session mode

Primary specialized workflow for photographing slides with Panasonic LX10/LX15. Include in V1.1; keep architecture ready from V1.0.

1. Create a session with camera profile, sensor calibration, focal length, aperture, orientation, focus/setup, light source and fixed capture exposure.
2. Import one or more evenly illuminated blank diffuser RAW references with matching geometry and optical settings. Reject clipped, near-black, incompatible or invalid references; show diagnostic histogram.
3. Build flat-field profile using the rawdevelop API, optionally with known defect map (`BuildFlatFieldWithDefects`). Set flat field before measuring neutral reference gains.
4. Use `DevelopDetailed` with `WBNeutralReference` and an appropriate neutral region; persist effective gains and reuse using `WBManual` for compatible slides. Use the actual capture-specific levels if different.
5. Import slide images, apply session calibration and chosen restoration preset, review low-confidence results and adjust individually.
6. Export batch using individual settings and full-resolution RCD.

Persist calibration artifacts with stable identifiers, source hashes and provenance; do not duplicate large arrays into each sidecar. Invalidate the session when optics, illumination, sensor geometry or relevant capture mode changes. Do not double-correct optical shading using both sensor flat field and RGB vignette; enable the latter only for residual or original-film vignetting. Never claim automatic restoration can recover physically lost dye detail.

## 9. Non-destructive settings and presets

Use versioned YAML sidecars named `<source filename>.rawstudio.yaml`, stored beside the source or in an explicitly selected writable project folder. Use a maintained pure-Go YAML library after license review. Validate schema, reject unknown critical fields and invalid numbers, and write atomically using temporary files in the same directory. Handle Windows replacement semantics explicitly. Never overwrite the source. Store source size, modification time and preferably a content hash to detect replacement; warn when source identity changes. Store paths relative to project root where feasible.

Illustrative schema (application-owned, not upstream API):

```yaml
schema_version: 1
source:
  filename: P1000124.RW2
  camera: Panasonic DMC-LX10
development:
  camera_profile: panasonic-lx10
  calibration_id: lx10-verified-mode-a
  demosaic: rcd
  exposure_ev: 0.65
  highlight_recovery: true
  white_balance:
    mode: session_reference
    session_id: slides-001
filters:
  - type: black_frame
    enabled: true
    config: {}
  - type: color_cast
    enabled: true
    config: {}
export:
  format: png
  bit_depth: 16
  color_space: srgb
```

Define typed configuration structs and schema migration functions. Serialize effective preset contents, not only a mutable preset name. Record dependency versions and calibration hashes. Undo/redo stores bounded setting snapshots, not full-resolution images; coalesce continuous slider drags into one undo action. Reset individual panel or all settings. Virtual variants may be added as named setting snapshots without duplicating RAW data.

Four independent preset types: camera profiles, capture sessions, development presets and export presets. Ship Neutral RAW, Natural Photo, High Dynamic Range (single exposure tone adjustment, not HDR merge), Portrait, Landscape, Vintage Slide, Orange Cast Removal, Faded Film and Archival Master. Defaults should be conservative; validate all presets against actual supported parameters. User presets load without recompilation.

## 10. Preview, cancellation and memory

Four display levels: embedded JPEG, thumbnail, fast preview, full-resolution render. Use Malvar for responsive preview and RCD for final output; offer exact RCD preview. If upstream has no reduced-resolution Bayer development API, develop at full resolution and downsample for display; do not pretend this reduces RAW compute cost. Add a dedicated upstream preview API later, preserving CFA phase and calibration. Preview and export may differ when automatic analysis runs at different resolutions; final review should support full-resolution results.

Debounce slider changes by about 150 ms. Cancel stale jobs via context; attach monotonically increasing render revisions and discard obsolete results even if cancellation was delayed. All widget creation and mutation occurs on UI thread; worker completion is posted via `App.Post` using its actual pinned signature. Coalesce UI updates, never flood the event queue. Handle shutdown and discarded callbacks safely.

Memory budget: NRGBA64 uses 8 bytes/pixel (20 MP = 160 MB decimal) plus sensor mosaic, scratch buffers and independent filter outputs. Cache metadata, thumbnails and a bounded number of expensive intermediate results. Use byte-accounted LRU; keys include source identity, algorithm revision, render quality, settings and calibration hash. Invalidate from the earliest modified stage. Avoid caching every full-resolution filter output. Never mutate cached source images. Limit parallel jobs by estimated peak memory and CPU; start with one full-resolution worker, configurable budget, and reserve capacity for interactive work. Reject oversized files before allocation where supported. Use bounded queues, context-aware workers and deterministic cleanup; no unbounded goroutine creation.

## 11. Batch and export

Batch accepts selected images with individual settings or an explicitly applied common preset. Snapshot settings before queueing. Job state: queued, decoding, developing, filtering, encoding, success, error, cancelled. Continue after per-file failure unless user cancels or global storage error prevents safe output. Show progress and actionable logs, and retry failed jobs. Output directory defaults to a dedicated Export subdirectory, not the original RAW path. Naming template supports source basename and optional suffix; resolve collisions before execution, default to no overwrite. Use atomic output writes and clean incomplete files on failure. Never delete original files.

| Format | V1 scope |
|---|---|
| PNG | 16-bit lossless, primary archival derivative |
| JPEG | 8-bit, configurable quality; explicit conversion |
| TIFF | V1.1 after verifying genuine 16-bit encoder support |
| JPEG XL / AVIF / WebP | Later, only with suitable pure-Go encoders |

Export at native resolution by default, optionally resize without unintended upscaling. Verify actual output bit depth, dimensions, orientation and color interpretation. Go standard encoders do not automatically preserve all EXIF/ICC metadata. Implement format-specific metadata handling or clearly warn and supply an accompanying metadata sidecar; never claim embedded metadata preservation without validation. Mark output as sRGB using supported format mechanisms; do not attach the original camera input profile to developed sRGB. Normalize orientation after rotating pixels. Offer privacy option to omit GPS and personal metadata. Preserve capture time where supported; distinguish filesystem times. No wide-gamut or HDR export in V1.

## 12. Format capability matrix

| Input | Current documented capability |
|---|---|
| Panasonic LX10/LX15 RW2 version 0360, RawFormat 4, compression 34316, 12-bit | Verified full sensor decode and development with correct calibration |
| LX9 and other RW2 | Recognition/metadata where available; do not claim full decode |
| Legacy Panasonic RAW, Leica RWL | Recognition and metadata where distinguishable |
| DNG, CR2/CR3, NEF, ARW, RAF, ORF, PEF, SRW | Content recognition where evidence exists, not full development |
| JPEG, PNG | Direct RGB filter workflow, subject to color handling |
| TIFF | Future input/export after encoder/decoder capability verification |

Do not infer support from filename extension. Surface detected format and actual capability independently. Unsupported files may display a valid embedded preview when available but must not be presented as fully developed RAWs.

## 13. Implementation sequence and acceptance criteria

### V1.0 — Desktop RAW developer

- Inspect and pin dependencies, document actual APIs and licensing. Implement headless engine first, then minimal GoYUI shell and real file workflow.
- LX10/LX15 RAW development with verified local profiles and saturation calibration; support clear missing-calibration and unsupported-format errors.
- Implement preview scheduler, histogram, image comparison, crop, typed filter panels and bounded cache.
- Implement YAML presets, sidecars, undo/redo and PNG/JPEG export. Include basic batch queue with per-file status and cancellation.
- Deliver README with exact installation/build/run instructions, example settings and supported formats. Include VS Code launch configuration and ignore executables/build artifacts.

### V1.1 — Slide restoration

- Add session wizard, reference management, flat-field and neutral-gain reuse, calibration compatibility checks, batch review and TIFF export if verified.

### V1.2 — Advanced development

- Upstream extensions: reduced-resolution RAW previews, Kelvin/tint and auto WB, RAW denoise, lens distortion and chromatic aberration, ICC management, RGB curves and HSL, additional camera decoders. Do not advertise absent algorithms.

### V2.0 — Optional intelligent restoration

- Separate optional AI parameter estimation, dust/scratch removal, JPEG artifact and banding reduction, local masks, generative object replacement (explicit opt-in), Vulkan compute. Keep original files and provenance. Do not make AI or GPU compute mandatory for normal processing.

## 14. Validation and delivery checklist

Follow the existing preference for compile validation and manual acceptance rather than generating new automated tests unless explicitly requested. Run gofmt on changed Go files, `go build ./...` with CGO_ENABLED=0, and the repository's existing supported checks. Use the documented GoYUI Windows build procedure and pinned close-veto patch if needed; verify the patch and license before distribution. Do not claim a build succeeded if it was not run.

Manual acceptance scenarios:

| Scenario | Expected result |
|---|---|
| Open verified LX10 capture with valid profile/levels | Correctly developed image and diagnostics |
| Open LX10 without valid white levels | Clear calibration error; no invented levels |
| Open recognized unsupported NEF | Accurate capability status; no fake RAW rendering |
| Drag sliders rapidly and change selection | UI stays responsive; no stale image replaces current result |
| Apply and undo filter | Original unchanged; same settings restore same result |
| Save, close and reopen sidecar | Settings, order and calibration identity restored |
| Open replaced source with existing sidecar | Source mismatch warning |
| Export 16-bit PNG | Actual 16-bit RGB/RGBA, expected dimensions and orientation |
| Batch with malformed file and collision | Other valid jobs continue; no silent overwrite |
| Cancel rendering/export and close | Safe shutdown, no partial final output |
| Run on memory-constrained machine | Concurrency bounded, informative resource errors |
| Slide session reference mismatch (V1.1) | Calibration reuse rejected or explicitly resolved |

Record real fixtures, dependency revisions, manual results, peak memory observations, known limitations and any deferred requirements. Use legally distributable fixtures only. Do not commit personal photos or camera profiles with unclear redistribution rights.

## 15. Codex execution instructions

Implement incrementally in the new repository. Start with a short API inventory and dependency compatibility report, then implement the smallest complete vertical slice: open one verified RW2, develop with explicit calibration, display via GoYUI and export a 16-bit PNG. Expand only after it compiles. Reuse existing public APIs; propose focused upstream changes when required. Do not modify upstream repositories without explicit authorization. Avoid speculative abstractions, duplicate filter algorithms, placeholder UI controls and unnecessary dependencies. At completion report changed files, actual build commands/results, verified features, deviations from this specification, remaining blockers and license issues.

## 16. Design decisions and limitations

The proposed app name, GPL distribution approach, YAML storage, Windows-first UI, CPU processing and phased roadmap are design choices, not previously confirmed requirements. The four README files were inspected during concept preparation; full source audit, dependency compatibility, profile availability and combined compilation remain unverified. In particular, real LX10 white-level calibration, exact widget signatures, profile redistribution permissions, reduced-resolution development and metadata encoding must be resolved during implementation. This document does not create or modify any GitHub repository.
