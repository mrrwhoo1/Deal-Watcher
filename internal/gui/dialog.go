package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// roundedModal is a full-canvas modal overlay with a dimmed backdrop and no
// square popup frame, so a rounded card keeps its rounded corners.
type roundedModal struct {
	widget.BaseWidget
	body     fyne.CanvasObject
	underlay *canvas.Rectangle
}

func newRoundedModal(body fyne.CanvasObject) *roundedModal {
	m := &roundedModal{
		body:     body,
		underlay: canvas.NewRectangle(color.NRGBA{0, 0, 0, 150}),
	}
	m.ExtendBaseWidget(m)
	return m
}

func (m *roundedModal) Tapped(*fyne.PointEvent) {} // absorb taps behind the modal

func (m *roundedModal) CreateRenderer() fyne.WidgetRenderer {
	return &roundedModalRenderer{m: m}
}

type roundedModalRenderer struct {
	m *roundedModal
}

func (r *roundedModalRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.m.underlay, r.m.body}
}

func (r *roundedModalRenderer) Destroy() {}

func (r *roundedModalRenderer) MinSize() fyne.Size {
	return r.m.body.MinSize()
}

func (r *roundedModalRenderer) Layout(size fyne.Size) {
	r.m.underlay.Resize(size)
	min := r.m.body.MinSize()
	w, h := fyne.Min(min.Width, size.Width), fyne.Min(min.Height, size.Height)
	r.m.body.Resize(fyne.NewSize(w, h))
	r.m.body.Move(fyne.NewPos((size.Width-w)/2, (size.Height-h)/2))
}

func (r *roundedModalRenderer) Refresh() {
	r.m.body.Refresh()
	r.m.underlay.Refresh()
}

func (ui *AppUI) showRoundedModal(body fyne.CanvasObject) *roundedModal {
	m := newRoundedModal(body)
	ui.win.Canvas().Overlays().Add(m)
	m.Resize(ui.win.Canvas().Size())
	return m
}

func (ui *AppUI) closeRoundedModal(m *roundedModal) {
	ui.win.Canvas().Overlays().Remove(m)
}
