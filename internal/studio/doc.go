// Package studio provides GoRAW Studio's non-destructive image processing and
// persistence. It is shared by the desktop and headless workflows.
//
// # Sources and development
//
// Probe identifies content and reads available metadata. Open also records a
// source digest. Supported Panasonic LX10/LX15 RW2 files require a local
// calibration matching the camera, capture mode and four CFA saturation
// codes. RAW development uses Malvar for fast previews and RCD for exact
// previews and export. JPEG and PNG inputs enter the RGB pipeline directly
// after color and orientation validation.
//
// EmbeddedPreview reads the Panasonic IFD0 JpgFromRaw range independently of
// RAW development. The byte range and JPEG pixel count are bounded. The
// returned image is suitable for viewing when sensor decoding or calibration
// fails. Render and Export require a developed image. Embedded JPEG support
// is limited to containers with the Panasonic RAW header.
//
// # Edits and export
//
// Settings hold RAW controls, full-resolution oriented crop coordinates and an
// ordered set of RGB adjustments. Photo.Save writes a versioned YAML sidecar.
// Sidecars accept legacy JSON, verify source and calibration digests, and record
// the processing revision. A project folder is optional. Its sidecar filenames
// include a source path digest to distinguish identical basenames.
//
// Export preserves the source and writes a new 16-bit sRGB PNG or 8-bit JPEG
// with a metadata companion. Preflight checks batch targets before rendering.
// Publication checks collisions again and does not replace existing output.
// The RAW working allocation limit applies to development. Decode, filtering
// and the desktop allocate additional memory.
//
// The application loads calibration matrices and fixtures locally. The Adobe
// DNG Converter-derived LX matrix is excluded from distribution pending
// confirmation of its redistribution terms.
package studio
