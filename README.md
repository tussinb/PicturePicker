# PicturePicker

A standalone macOS app to browse images in a folder and pick the ones you want. Selected images are copied into a `picked/` subfolder — source files are never modified or deleted.

## Features

- **Fullscreen grid view** — dynamically sizes thumbnails to fill your entire screen
- **Click to pick** — click any image to copy it to the `picked/` subfolder (click again to unpick)
- **Zoom overlay** — magnifying glass button on each image opens a full-size preview as a modal
- **Page navigation** — Space/Right arrow for next page, Left arrow for previous page, Esc to quit
- **Resume support** — re-opening the same folder detects previously picked files
- **Background prefetch** — next page thumbnails are loaded in the background for instant navigation
- **High-quality thumbnails** — CatmullRom (bicubic) downscaling from full-resolution images
- **Source protection** — only reads from the source folder, only writes/deletes inside `picked/`

## Supported Formats

JPG, JPEG, PNG, GIF, BMP, TIFF, WebP

## Requirements

- Go 1.21+
- macOS (uses Fyne GUI toolkit)

## Build

```bash
# Build binary
go build -o PicturePicker .

# Build macOS .app bundle (no terminal window on launch)
go install fyne.io/fyne/v2/cmd/fyne@latest
fyne package -os darwin -name PicturePicker
```

## Run

```bash
# Double-click the .app, or:
open PicturePicker.app

# Or run the binary directly:
./PicturePicker
```

## Controls

| Action | Key |
|--------|-----|
| Pick/unpick image | Click on image |
| Zoom (full size) | Click magnifying glass icon |
| Next page | Space or Right arrow |
| Previous page | Left arrow |
| Close zoom | Click anywhere, Esc, or Space |
| Quit | Esc |

## How It Works

1. Launch the app — it opens fullscreen
2. Select a folder (defaults to ~/Downloads)
3. Browse images page by page
4. Click images you want — they get copied to `<folder>/picked/`
5. Navigate with Space/arrows, quit with Esc
