# go-rawstudio

GoRAW Studio is a Windows-first RAW developer and photo restoration application. It saves edit settings beside the source and exports new images. The first release targets Panasonic DMC-LX10 and DMC-LX15 RW2 captures and supports direct sRGB JPEG and PNG editing.

## Build and run

Install Go 1.27.3 or later and Git. From the repository root in PowerShell, build with the GoYUI close-veto patch so the window can warn before discarding unsaved edits.

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows.ps1
.\rawstudio.exe
```

In VS Code, run the **GoRAW Studio (built Windows executable)** launch configuration after building. To compile-check the unpatched dependencies, run `$env:CGO_ENABLED = '0'` followed by `go build ./...`.

## Edit and export

1. Use **Open file**, **Open folder**, or drop a file on the window. Folder opening adds files from the selected directory. Select a row to render it and use Ctrl-click or Shift-click to select multiple rows.
2. Load a matching calibration for RAW files. A temporary embedded JPEG preview is labeled when one is available. Fast RAW previews use Malvar. **Exact preview** and RAW export use full-resolution RCD. Automatic RGB corrections can differ between fast previews and export because they analyze different resolutions.
3. Use **Crop**, **Compare**, the adjustment controls, or a development preset. **Compare** shows the developed baseline and the edited image at matching dimensions. Presets and pasted edits apply to the selected rows.
4. **Save edits** writes `<source filename>.rawstudio.yaml`. The app checks the source digest, calibration digest and processing revision when reopening a sidecar. A saved sidecar or custom preset uses JSON syntax, a subset of YAML 1.2.
5. **Export selection** and **Export all** write native-resolution 16-bit sRGB PNG by default. Choose JPEG for 8-bit output and set quality as needed. Set a maximum edge in pixels to reduce the size before output sharpening. The default destination is an `Export` directory beside each source. Existing targets are protected. Each output has a `.metadata.json` companion for available capture details. **Private metadata** omits source details from that companion.

The same executable can export several files without opening a window. With no sidecar it uses neutral settings.

```powershell
.\rawstudio.exe -export -calibration .\lx15-calibration.json -out .\Export .\P1000124.RW2
.\rawstudio.exe -export -jpeg -quality 92 -max-edge 2000 -private .\scan.png
```

A custom preset uses schema version 1 and complete settings. Crop coordinates in saved settings refer to the oriented image at full resolution.

```json
{
  "schema_version": 1,
  "settings": {
    "raw_exposure_ev": 0.25,
    "highlight_recovery": true,
    "filters": [
      {"type": "auto_levels", "enabled": true},
      {"type": "saturation", "enabled": true, "amount": 0.1}
    ]
  }
}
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

One worker runs previews and exports. The app accepts at most 25 megapixels and 128 MiB per source. Only the current fast preview's developed image is cached. The decoder exposes the embedded JPEG after a successful sensor decode. TIFF export and slide-session calibration are outside V1.0.

## Dependencies and validation

The pinned revisions are recorded in `go.mod` and `go.sum`. GoYUI supplies the desktop widgets, rawdecode supplies RAW identification and sensor decode, rawdevelop supplies calibrated development, and photofilters supplies typed RGB adjustments and analysis. Rawdevelop declares GPL-2.0-only, rawdecode ships the GPL version 2 license text, and GoYUI and photofilters use MIT. Camera profiles and RAW fixtures are supplied locally because redistribution rights vary by file.

The decoder's cached LX15 reference capture with SHA-256 `f4b82be409dda0112f650a9a880859f564d01cacba6a0a8ce0fc68cd5733fefa` exported as 5472 × 3648, 16-bit RGB PNG with an sRGB chunk. Headless checks also covered missing calibration, a malformed input in a mixed batch, an existing output collision, JPEG export and import, sidecar round trips, crop dimensions, source replacement and cancellation at encoding. The patched Windows executable opened a native window using Vulkan. [Input fixture and upstream validation](https://github.com/archeopternix/go-rawdecode/blob/3ead195df611ba34fcbf4131070c8401e2fa0888/docs/rw2-format.md)
