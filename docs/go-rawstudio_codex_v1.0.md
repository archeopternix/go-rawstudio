# GoRAW Studio remaining concept

The [desktop GoDoc](../cmd/rawstudio/doc.go) and [processing GoDoc](../internal/studio/doc.go) describe the implemented V1.0 behavior. The [README](../README.md) contains build instructions, examples and validation results.

## Release inputs

Keep the Adobe DNG Converter-derived LX family matrix and the upstream LX15 fixture local until their redistribution terms are confirmed. The LX10 reference capture is available from the raw.pixls.us CC0 archive. Any additional fixture or profile bundled with a release needs documented provenance and redistribution terms. [Upstream profile and fixture provenance](https://github.com/archeopternix/go-rawdevelop/blob/ab341d1905f9c57e433fe83caf4dbcd5a74c516f/docs/camera-profiles.md)

## V1.1 Slide restoration

1. Create a capture session with a camera profile, sensor calibration, focal length, aperture, orientation, focus setup, light source and fixed capture exposure.
2. Import evenly illuminated blank diffuser RAW references with matching capture settings. Reject clipped, near-black or incompatible references and show their histogram.
3. Build a reusable flat-field profile with the decoder's geometry and optional defect map. Apply the flat field before measuring neutral-reference gains.
4. Save the effective white-balance gains and reuse them as manual gains for compatible slides. Recheck sensor levels and session compatibility before each reuse.
5. Apply session calibration and a restoration preset to a batch. Flag low-confidence results for review and allow per-image edits.
6. Export with full-resolution RCD. Add TIFF export once an encoder's 16-bit output has been verified.

Store calibration artifacts separately from per-image settings. Give them stable identifiers, source hashes and provenance. Invalidate reuse when optics, illumination, sensor geometry or relevant capture mode changes. Use RGB vignette correction for residual shading or original-film vignetting where appropriate.

## V1.2 Advanced development

Add reduced-resolution RAW previews that preserve CFA phase and calibration, Kelvin and tint, automatic RAW white balance, RAW denoise, lens distortion and chromatic aberration correction, ICC management, RGB curves and HSL, and further sensor decoders. Implement sensor and image algorithms in the corresponding upstream libraries.

## V2.0 Optional intelligent restoration

Consider optional parameter estimation, dust and scratch removal, JPEG artifact and banding reduction, local masks, opt-in generative object replacement and Vulkan compute. Preserve originals and provenance. Keep the standard workflow usable without AI or GPU compute.
