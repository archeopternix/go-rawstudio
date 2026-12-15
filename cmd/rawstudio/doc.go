// Command rawstudio runs the Windows-first GoRAW Studio desktop and its
// headless exporter.
//
// # Desktop workflow
//
// Open files with the Windows multi-file picker, open a directory, or drop
// a file on the window. The desktop uses one processing worker and a 64 MiB
// cache for developed fast previews. The filmstrip fills in as files are
// rendered. Embedded JPEG opens the camera's preview separately from the
// developed image. Fast preview returns to the editable view.
//
// Ctrl+O opens files, Ctrl+S saves edits, Ctrl+E exports the selection,
// Ctrl+Z and Ctrl+Y undo and redo, Ctrl+Page Up and Ctrl+Page Down switch
// photos, Ctrl+0 fits, Ctrl+1 opens the 100% viewer, and Ctrl+B compares.
//
// The desktop reads the Windows light or dark preference at startup. Window
// size and panel split are stored in GoRAW Studio/window.json under the user
// configuration directory. The -window-config flag accepts a separate writable
// settings file. The Windows build script applies the pinned GoYUI close-veto
// patch so the desktop can ask before discarding unsaved edits.
//
// # Headless workflow
//
// Use -export with one or more source paths. Use -calibration for RAW,
// -project for project sidecars, and -export-preset for saved output settings.
// Explicit export flags override fields from the preset. The remaining
// options are listed by rawstudio -help.
package main
