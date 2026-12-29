package gui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func findButton(o fyne.CanvasObject, label string) *widget.Button {
	switch v := o.(type) {
	case *widget.Button:
		if v.Text == label {
			return v
		}
	case *fyne.Container:
		for _, child := range v.Objects {
			if b := findButton(child, label); b != nil {
				return b
			}
		}
	case *container.Scroll:
		return findButton(v.Content, label)
	}
	return nil
}

func TestBrowserDownloadNotice(t *testing.T) {
	a := test.NewApp()
	w := test.NewWindow(text("Deal Watcher", cText, 14, false))
	ui := &AppUI{fyneApp: a, win: w}

	ui.showBrowserDownloadNotice()
	if ui.browserNotice == nil {
		t.Fatal("expected browser download notice modal")
	}
	if len(w.Canvas().Overlays().List()) != 1 {
		t.Fatal("expected one modal overlay")
	}
	// Repeated detections must not stack duplicate popups.
	ui.showBrowserDownloadNotice()
	if len(w.Canvas().Overlays().List()) != 1 {
		t.Fatal("duplicate notice overlay")
	}
	ok := findButton(ui.browserNotice.body, "Got it")
	if ok == nil {
		t.Fatal("Got it button missing from notice")
	}
	ok.OnTapped()
	if ui.browserNotice != nil || len(w.Canvas().Overlays().List()) != 0 {
		t.Fatal("notice did not close on Got it")
	}
	w.Close()
}
