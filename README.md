# go-rawstudio

GoRAW Studio is a Windows-first RAW developer and photo restoration application. It saves edit settings beside the source or in a project folder and exports new images. It targets Panasonic DMC-LX10 and DMC-LX15 RW2 captures and supports direct sRGB JPEG and PNG editing.

## Build and run

Install Go 1.27.3 or later and Git. From the repository root in PowerShell, build with the GoYUI close-veto patch so the window can warn before discarding unsaved edits.

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows.ps1
.\rawstudio.exe
```

In VS Code, run the **GoRAW Studio (built Windows executable)** launch configuration after building. To compile-check the unpatched dependencies, run `$env:CGO_ENABLED = '0'` followed by `go build ./...`. See the [desktop GoDoc](cmd/rawstudio/doc.go) and [processing GoDoc](internal/studio/doc.go) for implementation details.

## Edit and export

1. Use **Open files**, **Open folder**, or drop a file on the window. Windows supports selecting several files in the native picker. The filmstrip fills in as files are rendered. Use Ctrl-click or Shift-click in the file list to select multiple rows.
2. Use **Embedded JPEG** to view the camera preview when the Panasonic RAW contains one. It can also appear automatically when the RAW cannot be developed. Load a matching calibration and use **Calibration details** to inspect its capture mode and provenance. **RAW white balance** offers as-shot, manual gains, and a neutral reference in sensor coordinates. Fast RAW previews use Malvar. **Exact preview**, **100%**, and RAW exports use full-resolution RCD.
3. Use **Crop**, **Compare**, the adjustment controls, or a development preset. **Compare** uses a fast preview with matching image dimensions. Black-frame removal can supply the vignette analysis region. An explicit crop takes precedence over automatic cropping. **Use detected frame crop** saves the detected rectangle as an explicit crop. Automatic filters can give different results at preview and export resolutions.
4. **Save edits** writes YAML and checks the source digest, calibration digest and processing revision on reopen. Existing JSON sidecars still open. Choose **Project folder** to save there instead. Project sidecar filenames include a source path digest to distinguish identical basenames. If the project has no sidecar for a source, the app checks beside that source.
5. **Export selection** and **Export all** write native-resolution 16-bit sRGB PNG by default. JPEG, output size, and privacy options can be loaded from an export preset. The app checks batch collisions before developing images and protects existing targets during publication. **Batch log** shows per-file activity and **Retry failed** reruns failed or cancelled files with the current export settings. Each output has a `.metadata.json` companion.

Shortcuts include Ctrl+O (open), Ctrl+S (save), Ctrl+E (export selection), Ctrl+Z/Ctrl+Y (undo/redo), Ctrl+Page Up/Down (switch photo), Ctrl+0 (fit), Ctrl+1 (100%), and Ctrl+B (compare). On Windows, the app reads the system light/dark preference at startup and saves the window size and panel split. Use `-window-config .\window.json` to store preferences at a different writable path.

The same executable can export several files without opening a window. With no sidecar it uses neutral settings.

```powershell
.\rawstudio.exe -export -calibration .\lx15-calibration.json -out .\Export .\P1000124.RW2
.\rawstudio.exe -export -jpeg -quality 92 -max-edge 2000 -private .\scan.png
.\rawstudio.exe -export -project .\Edits -export-preset .\web.yaml .\scan.png
```

A development preset uses schema version 1 and complete settings. Crop coordinates refer to the oriented image at full resolution.

```yaml
schema_version: 1
settings:
  raw_exposure_ev: 0.25
  highlight_recovery: true
  filters:
    - type: auto_levels
      enabled: true
    - type: saturation
      enabled: true
      amount: 0.1
```

An export preset uses the same schema version. Relative output directories resolve beside the preset. The CLI flags override corresponding preset fields.

```yaml
schema_version: 1
export:
  directory: Export
  suffix: -web
  jpeg: true
  quality: 90
  max_edge: 2000
  private: true
```

## RAW calibration and input support

Supply a verified local [rawdevelop matrix profile](https://github.com/archeopternix/go-rawdevelop/blob/ab341d1905f9c57e433fe83caf4dbcd5a74c516f/docs/camera-profiles.md) and a calibration JSON file. The calibration must match the camera, ISO, sensor geometry, bit depth, RAW version and compression. White codes are listed in CFA site order. Relative profile paths resolve beside the calibration file.

This example describes the pinned decoder's LX15 reference capture. Use the values verified for your own capture mode when opening other files.

```json
{
  "id": "lx15-reference",
  "provenance": "go-rawdevelop reference capture, RawTherapee 5.9-1",
  "profile": "panasonic-lx10-d65.local.json",
  "make": "Panasonic",
  "model": "DMC-LX15",
  "width": 5488,
  "height": 3664,
  "bits": 12,
  "iso": 125,
  "raw_version": "0360",
  "compression": 34316,
  "white": [4060, 4060, 4060, 4060]
}
```

| Input | Capability |
| --- | --- |
| Panasonic LX10/LX15 RW2, version 0360, RawFormat 4, compression 34316, 12-bit | RAW development with matching calibration |
| Other RAW files | Content recognition and metadata where supported by the decoder |
| JPEG, PNG | Direct editing for standard sRGB inputs. Untagged RGB is assumed to be sRGB. Convert ICC-tagged images and apply any RGB EXIF rotation before opening. |

One worker runs previews and exports. The app accepts at most 25 megapixels and 128 MiB per source. Developed fast previews use a 64 MiB least-recently-used cache. `-raw-memory-mib` sets the RAW developer's working allocation limit (512 MiB by default). Decoder buffers, RGB filters and the desktop have additional memory costs. Embedded Panasonic JPEGs are read independently of RAW development and are view-only. TIFF export and slide-session calibration remain in the [concept backlog](docs/go-rawstudio_codex_v1.0.md).

## Dependencies and validation

The pinned revisions are recorded in `go.mod` and `go.sum`. GoYUI supplies desktop widgets, rawdecode supplies RAW identification and sensor decode, rawdevelop supplies calibrated development, and photofilters supplies typed RGB adjustments and analysis. Rawdevelop declares GPL-2.0-only, rawdecode ships the GPL version 2 license text, and GoYUI and photofilters use MIT. Settings use the [MIT-licensed go-yaml parser](https://pkg.go.dev/github.com/goccy/go-yaml@v1.19.2). Camera profiles and RAW fixtures are supplied locally because redistribution rights vary by file.

Both reference captures exported as 5472 × 3648, 16-bit sRGB PNG. The LX10 sample has SHA-256 `7c63ca645b22ce5914b3c223e44c6b18e293e0c3d052a1206636dfbfb6c9a65e`. Its RCD export peaked at about 650 MiB of process working set on Windows. The LX15 sample hash is `f4b82be409dda0112f650a9a880859f564d01cacba6a0a8ce0fc68cd5733fefa`. [Input fixtures and upstream validation](https://github.com/archeopternix/go-rawdecode/blob/3ead195df611ba34fcbf4131070c8401e2fa0888/docs/rw2-format.md)

Headless checks covered missing calibration, LX10 manual and neutral-region white balance, mixed batches, output collisions, JPEG export and import, YAML sidecar round trips, crop and rotation, source replacement, and cancellation at encoding. A Nikon D90 NEF was identified by content and reported as unsupported. [Nikon D90 fixture](https://raw.pixls.us/getfile.php/1325/nice/Nikon%20-%20D90%20-%2012bit%2012bit%20compressed%20%28Lossy%20%28type%202%29%29%20%283%3A2%29.NEF)

The patched Windows executable opened using Vulkan and saved preferences to a writable `-window-config` path. Desktop checks covered rapid edits and source switching, undo/redo, save/reopen, the 100% viewer and the unsaved-close guard. Windows automation selected two files in the native picker and exercised the Open and Next Photo shortcut routes.

The LX10 and LX15 reference files each supplied a 1920 × 1280 embedded JPEG without calibration. The same LX10 preview opened from a copy with a truncated sensor payload, while sensor decoding failed. [Panasonic JpgFromRaw tag reference](https://www.chiark.greenend.org.uk/doc/libimage-exiftool-perl/html/TagNames/PanasonicRaw.html)
