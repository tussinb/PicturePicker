package main

import (
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const minThumb = 300 // minimum cell size to determine col/row count

var imageExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
	".bmp": true, ".tiff": true, ".tif": true, ".webp": true,
}

// tappableImage is an image you can click.
type tappableImage struct {
	widget.BaseWidget
	img   *canvas.Image
	onTap func()
}

func newTappableImage(img *canvas.Image, onTap func()) *tappableImage {
	t := &tappableImage{img: img, onTap: onTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tappableImage) Tapped(_ *fyne.PointEvent)            { t.onTap() }
func (t *tappableImage) TappedSecondary(_ *fyne.PointEvent)   {}
func (t *tappableImage) CreateRenderer() fyne.WidgetRenderer  { return &tappableImageRenderer{t: t} }

type tappableImageRenderer struct{ t *tappableImage }

func (r *tappableImageRenderer) Layout(size fyne.Size) {
	r.t.img.Resize(size)
	r.t.img.Move(fyne.NewPos(0, 0))
}
func (r *tappableImageRenderer) MinSize() fyne.Size           { return fyne.NewSize(1, 1) }
func (r *tappableImageRenderer) Refresh()                     { r.t.img.Refresh() }
func (r *tappableImageRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.t.img} }
func (r *tappableImageRenderer) Destroy()                     {}

type picker struct {
	win         fyne.Window
	folder      string
	files       []string
	picked      map[string]bool
	page        int
	totalPages  int
	perPage     int
	gridCols    int
	gridRows    int
	cellW       int
	cellH       int
	grid        *fyne.Container
	statusLabel *widget.Label
	pageLabel   *widget.Label

	thumbMu    sync.RWMutex
	thumbCache map[string]image.Image
	thumbSize  int

	zoomOverlayActive bool
	zoomDismiss       func()
}

func main() {
	a := app.New()
	w := a.NewWindow("PicturePicker")

	p := &picker{
		win:          w,
		picked:       make(map[string]bool),
		thumbCache: make(map[string]image.Image),
	}

	p.statusLabel = widget.NewLabel("No folder selected")
	p.pageLabel = widget.NewLabel("")

	openBtn := widget.NewButton("Open Folder", func() {
		p.openFolder()
	})

	topBar := container.NewBorder(nil, nil,
		p.statusLabel,
		container.NewHBox(openBtn, p.pageLabel),
	)

	p.grid = container.NewGridWithColumns(1)

	helpLabel := widget.NewLabel("Click = pick  |  Space/→ = next  |  ← = prev  |  Esc = quit")
	helpLabel.Alignment = fyne.TextAlignCenter

	content := container.NewBorder(topBar, helpLabel, nil, nil, p.grid)
	w.SetContent(content)

	w.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		if p.zoomOverlayActive {
			if ev.Name == fyne.KeyEscape || ev.Name == fyne.KeySpace {
				if p.zoomDismiss != nil {
					p.zoomDismiss()
				}
			}
			return
		}
		switch ev.Name {
		case fyne.KeySpace, fyne.KeyRight:
			p.nextPage()
		case fyne.KeyLeft:
			p.prevPage()
		case fyne.KeyEscape:
			p.quit()
		}
	})

	w.SetFullScreen(true)
	w.ShowAndRun()
}

// calcGrid determines cols/rows from available space, then computes exact cell sizes.
func (p *picker) calcGrid() (cols, rows, perPage, cellW, cellH int) {
	winSize := p.win.Canvas().Size()
	pad := float64(theme.Padding())

	availW := float64(winSize.Width)
	availH := float64(winSize.Height)
	if availW < float64(minThumb) {
		availW = float64(minThumb)
	}
	if availH < float64(minThumb) {
		availH = float64(minThumb)
	}

	cols = int((availW + pad) / (float64(minThumb) + pad))
	rows = int((availH + pad) / (float64(minThumb) + pad))
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}

	cellW = int((availW - float64(cols-1)*pad) / float64(cols))
	cellH = int((availH - float64(rows-1)*pad) / float64(rows))
	if cellW < minThumb {
		cellW = minThumb
	}
	if cellH < minThumb {
		cellH = minThumb
	}

	perPage = cols * rows
	return
}

func (p *picker) openFolder() {
	d := dialog.NewFolderOpen(func(lu fyne.ListableURI, err error) {
		if err != nil || lu == nil {
			return
		}
		folder := lu.Path()
		p.folder = folder
		p.picked = make(map[string]bool)
		p.page = 0
		p.thumbSize = 0

		p.thumbMu.Lock()
		p.thumbCache = make(map[string]image.Image)
		p.thumbMu.Unlock()

		p.files = nil
		entries, _ := os.ReadDir(folder)
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if imageExts[ext] {
				p.files = append(p.files, e.Name())
			}
		}
		sort.Strings(p.files)

		if len(p.files) == 0 {
			dialog.ShowInformation("No Images", "No image files found in this folder.", p.win)
			return
		}

		pickedDir := filepath.Join(p.folder, "picked")
		os.MkdirAll(pickedDir, 0o755)
		p.scanExistingPicks(pickedDir)

		p.recalcAndShow()
	}, p.win)

	home, err := os.UserHomeDir()
	if err == nil {
		dlPath := filepath.Join(home, "Downloads")
		if uri, err2 := storage.ListerForURI(storage.NewFileURI(dlPath)); err2 == nil {
			d.SetLocation(uri)
		}
	}

	d.Resize(fyne.NewSize(800, 600))
	d.Show()
}

func (p *picker) scanExistingPicks(pickedDir string) {
	sourceSet := make(map[string]bool, len(p.files))
	for _, f := range p.files {
		sourceSet[f] = true
	}

	entries, err := os.ReadDir(pickedDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if sourceSet[e.Name()] {
			p.picked[e.Name()] = true
		}
	}
}

func (p *picker) pageFiles(page int) []string {
	start := page * p.perPage
	end := start + p.perPage
	if start >= len(p.files) {
		return nil
	}
	if end > len(p.files) {
		end = len(p.files)
	}
	return p.files[start:end]
}

func (p *picker) prefetchThumbs(page int) {
	files := p.pageFiles(page)
	if len(files) == 0 {
		return
	}

	tw, th := p.cellW, p.cellH

	var wg sync.WaitGroup
	for _, fname := range files {
		fpath := filepath.Join(p.folder, fname)

		p.thumbMu.RLock()
		_, ok := p.thumbCache[fpath]
		p.thumbMu.RUnlock()
		if ok {
			continue
		}

		wg.Add(1)
		go func(fp string) {
			defer wg.Done()
			thumb := generateThumbnail(fp, tw, th)
			p.thumbMu.Lock()
			p.thumbCache[fp] = thumb
			p.thumbMu.Unlock()
		}(fpath)
	}
	wg.Wait()
}

func (p *picker) updateGridParams() {
	cols, rows, pp, cw, ch := p.calcGrid()
	p.gridCols = cols
	p.gridRows = rows
	p.perPage = pp
	p.cellW = cw
	p.cellH = ch
	p.totalPages = int(math.Ceil(float64(len(p.files)) / float64(p.perPage)))

	newThumbSize := cw
	if ch < newThumbSize {
		newThumbSize = ch
	}
	if newThumbSize != p.thumbSize {
		p.thumbMu.Lock()
		p.thumbCache = make(map[string]image.Image)
		p.thumbMu.Unlock()
		p.thumbSize = newThumbSize
	}

	if p.page >= p.totalPages {
		p.page = p.totalPages - 1
	}
	if p.page < 0 {
		p.page = 0
	}
}

func (p *picker) recalcAndShow() {
	p.updateGridParams()
	p.statusLabel.SetText(fmt.Sprintf("%s  (%d images, %dx%d)", p.folder, len(p.files), p.gridCols, p.gridRows))
	p.showPage()
}

func (p *picker) showPage() {
	if len(p.files) == 0 {
		return
	}

	p.updateGridParams()
	p.prefetchThumbs(p.page)

	pageFiles := p.pageFiles(p.page)

	p.grid.RemoveAll()
	p.grid.Layout = layout.NewGridLayoutWithColumns(p.gridCols)
	p.pageLabel.SetText(fmt.Sprintf("Page %d / %d  (%d picked)", p.page+1, p.totalPages, len(p.picked)))

	for _, fname := range pageFiles {
		p.grid.Add(p.makeTile(fname))
	}

	// Fill remaining cells with empty spacers so the grid rows stay even
	remainder := p.perPage - len(pageFiles)
	for range remainder {
		p.grid.Add(layout.NewSpacer())
	}

	p.grid.Refresh()

	if p.page+1 < p.totalPages {
		go p.prefetchThumbs(p.page + 1)
	}
}

func (p *picker) makeTile(fname string) fyne.CanvasObject {
	fpath := filepath.Join(p.folder, fname)
	isPicked := p.picked[fname]

	p.thumbMu.RLock()
	thumb := p.thumbCache[fpath]
	p.thumbMu.RUnlock()
	if thumb == nil {
		thumb = image.NewRGBA(image.Rect(0, 0, p.cellW, p.cellH))
	}

	imgWidget := canvas.NewImageFromImage(thumb)
	imgWidget.FillMode = canvas.ImageFillContain

	tappable := newTappableImage(imgWidget, func() {
		p.togglePick(fname)
	})

	zoomBtn := widget.NewButtonWithIcon("", theme.ZoomInIcon(), func() {
		p.showFull(fpath)
	})

	zoomOverlay := container.NewBorder(
		container.NewHBox(layout.NewSpacer(), zoomBtn),
		nil, nil, nil,
	)

	imgStack := container.NewStack(tappable, zoomOverlay)

	if isPicked {
		border := canvas.NewRectangle(color.Transparent)
		border.StrokeWidth = 3
		border.StrokeColor = color.NRGBA{R: 76, G: 175, B: 80, A: 255}
		border.FillColor = color.Transparent

		checkLabel := canvas.NewText("✓", color.NRGBA{R: 76, G: 175, B: 80, A: 255})
		checkLabel.TextSize = 28
		checkLabel.TextStyle.Bold = true
		checkOverlay := container.NewBorder(
			nil, container.NewHBox(layout.NewSpacer(), container.NewPadded(checkLabel)),
			nil, nil,
		)

		return container.NewStack(border, imgStack, checkOverlay)
	}

	return imgStack
}

func generateThumbnail(fpath string, maxW, maxH int) image.Image {
	f, err := os.Open(fpath)
	if err != nil {
		return placeholder(maxW, maxH)
	}
	defer f.Close()

	src, _, err := image.Decode(f)
	if err != nil {
		return placeholder(maxW, maxH)
	}

	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW == 0 || srcH == 0 {
		return placeholder(maxW, maxH)
	}

	scale := float64(maxW) / float64(srcW)
	if s := float64(maxH) / float64(srcH); s < scale {
		scale = s
	}
	dstW := int(float64(srcW) * scale)
	dstH := int(float64(srcH) * scale)
	if dstW < 1 {
		dstW = 1
	}
	if dstH < 1 {
		dstH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	return dst
}

func placeholder(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	grey := color.NRGBA{R: 80, G: 80, B: 80, A: 255}
	for y := range h {
		for x := range w {
			img.Set(x, y, grey)
		}
	}
	return img
}

func (p *picker) togglePick(fname string) {
	dest := filepath.Join(p.folder, "picked", fname)

	if p.picked[fname] {
		delete(p.picked, fname)
		os.Remove(dest)
	} else {
		p.picked[fname] = true
		src := filepath.Join(p.folder, fname)
		copyFile(src, dest)
	}
	p.showPage()
}

func (p *picker) showFull(fpath string) {
	if p.zoomOverlayActive {
		return
	}

	f, err := os.Open(fpath)
	if err != nil {
		dialog.ShowError(err, p.win)
		return
	}
	defer f.Close()

	img, _, err := image.Decode(f)
	if err != nil {
		dialog.ShowError(err, p.win)
		return
	}

	imgWidget := canvas.NewImageFromImage(img)
	imgWidget.FillMode = canvas.ImageFillContain

	backdrop := canvas.NewRectangle(color.NRGBA{R: 0, G: 0, B: 0, A: 210})

	hint := canvas.NewText("Click anywhere or press Esc / Space to close", color.NRGBA{R: 180, G: 180, B: 180, A: 255})
	hint.TextSize = 13
	hint.Alignment = fyne.TextAlignCenter

	content := container.NewBorder(nil, container.NewCenter(hint), nil, nil, imgWidget)

	dismissBtn := widget.NewButton("", func() {
		if p.zoomDismiss != nil {
			p.zoomDismiss()
		}
	})
	dismissBtn.Importance = widget.LowImportance

	overlay := container.NewStack(backdrop, dismissBtn, container.NewPadded(content))

	p.zoomOverlayActive = true
	p.win.Canvas().Overlays().Add(overlay)

	p.zoomDismiss = func() {
		if !p.zoomOverlayActive {
			return
		}
		p.zoomOverlayActive = false
		p.win.Canvas().Overlays().Remove(overlay)
		p.zoomDismiss = nil
	}
}

func (p *picker) nextPage() {
	if len(p.files) == 0 {
		return
	}
	if p.page < p.totalPages-1 {
		p.page++
		p.showPage()
	} else {
		msg := fmt.Sprintf("Last page reached.\n\n%d images picked.", len(p.picked))
		dialog.ShowInformation("Done", msg, p.win)
		p.quit()
	}
}

func (p *picker) prevPage() {
	if p.page > 0 {
		p.page--
		p.showPage()
	}
}

func (p *picker) quit() {
	if len(p.picked) > 0 {
		msg := fmt.Sprintf("%d images copied to:\n%s", len(p.picked), filepath.Join(p.folder, "picked"))
		d := dialog.NewInformation("Done", msg, p.win)
		d.SetOnClosed(func() {
			p.win.Close()
		})
		d.Show()
	} else {
		p.win.Close()
	}
}

func copyFile(src, dst string) error {
	s, err := os.Open(src)
	if err != nil {
		return err
	}
	defer s.Close()

	d, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer d.Close()

	_, err = io.Copy(d, s)
	return err
}
