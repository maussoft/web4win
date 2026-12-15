//go:build linux

// Package gtkui is the window on Linux, with GTK 4. It shows the pages of
// package app, which package raster draws in software; the rest of the
// window is made of widgets, as are the text fields of forms, which lie
// over the page.
package gtkui

import (
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/jwijenbergh/puregotk/v4/gdk"
	"github.com/jwijenbergh/puregotk/v4/gio"
	"github.com/jwijenbergh/puregotk/v4/glib"
	"github.com/jwijenbergh/puregotk/v4/gobject"
	"github.com/jwijenbergh/puregotk/v4/gtk"
	"github.com/jwijenbergh/puregotk/v4/pango"
	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/raster"
	"github.com/maussoft/web4win/internal/script"
)

const repoURL = "https://github.com/maussoft/web4win"

// Window is the browser window. All of it runs on the thread that calls
// Run, except Post.
type Window struct {
	win     *gtk.Window
	loop    *glib.MainLoop
	label   *gtk.Label // the status, over the page
	b       *app.Browser
	view    *view
	strip   *strip
	bar     *bar
	addr    *address
	list    *list
	menu    *menu // the one that is open, or nil
	fonts   *raster.Fonts
	version string
	device  float64 // pixels of the screen per unit of the window
	scale   float64 // and per CSS pixel: text can be larger

	status      string
	download    string
	statusTimer *time.Timer
	loading     bool // the page of the active tab
	resized     bool // lay out the page again
	drawing     bool // frame is to be called
	quit        bool
	render      *time.Timer
	renderSoon  bool // render is to call RenderLoaded

	// Functions that GTK calls. The binding keeps one of each pointer, of
	// which there can be no more than 2000.
	onPost, onFrame, onPopup glib.SourceFunc
	onCommand, onScrollKey   gtk.ShortcutFunc
	onAnswer                 gio.AsyncReadyCallback
	answer                   func(result uintptr)
	onItem                   func(gio.SimpleAction, uintptr)
	onMenuClosed             func(gtk.Popover)
	dialog                   dialogFuncs

	mu    sync.Mutex
	queue []func()
}

// Run shows the window and returns the exit code. It has to be called on
// the main thread.
func Run(version, start string) int {
	if start == "" {
		start = "about:home"
	}
	w, err := open(version)
	if err != nil {
		slog.Error("window", "err", err)
		fmt.Fprintln(os.Stderr, "web4win:", err)
		return 1
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		signal.Stop(stop) // the next one ends the program
		w.Post(w.Close)
	}()
	w.b.NewTab(start, 0, true)
	w.win.Present()
	if !w.quit {
		w.loop.Run()
	}
	w.destroy()
	return 0
}

// destroy stops the browser and takes the window away.
func (w *Window) destroy() {
	w.b.Shutdown()
	w.closeMenu()
	w.list.pop.Unparent()
	w.win.Destroy()
}

// open makes the window, without a tab.
func open(version string) (*Window, error) {
	glib.SetPrgname(app.Name) // the class of the window
	glib.SetApplicationName(app.Name)
	if !gtk.InitCheck() {
		return nil, fmt.Errorf("there is no display to open a window on")
	}
	gtk.WindowSetDefaultIconName(app.Name) // installed by the .deb in the hicolor theme
	w := &Window{version: version, fonts: &raster.Fonts{}, device: 1, scale: 1, loop: glib.NewMainLoop(glib.MainContextDefault(), false)}
	if dir, err := os.UserCacheDir(); err != nil {
		slog.Warn("fonts", "err", err)
	} else if w.fonts.System, err = raster.LoadSystemFonts(filepath.Join(dir, "web4win")); err != nil {
		slog.Warn("fonts", "err", err) // the Go fonts are used
	}
	w.onPost = func(uintptr) bool {
		w.runPosted()
		return false
	}
	w.onFrame = func(uintptr) bool {
		w.frame()
		return false
	}
	w.onAnswer = func(_, result, _ uintptr) {
		if f := w.answer; f != nil {
			w.answer = nil
			f(result)
		}
	}

	w.label = gtk.NewLabel("")
	w.label.SetHalign(gtk.AlignStartValue)
	w.label.SetValign(gtk.AlignEndValue)
	w.label.SetEllipsize(pango.EllipsizeEndValue)
	w.label.SetMaxWidthChars(100)
	w.label.SetCanTarget(false)
	w.label.AddCssClass("background")
	w.label.SetVisible(false)

	w.win = gtk.NewWindow()
	w.win.SetTitle(app.Name)
	w.win.SetDefaultSize(1100, 760)
	css := gtk.NewCssProvider()
	css.LoadFromString(style)
	gtk.StyleContextAddProviderForDisplay(gdk.DisplayGetDefault(), css, 600) // GTK_STYLE_PROVIDER_PRIORITY_APPLICATION
	w.menuEvents()
	w.strip = newStrip(w)
	w.bar = newBar(w) // and the address bar
	w.list = newList(w)
	var page *gtk.Widget
	w.view, page = newView(w)
	content := gtk.NewBox(gtk.OrientationVerticalValue, 0)
	content.Append(&w.strip.box.Widget)
	content.Append(&w.bar.box.Widget)
	content.Append(page)
	w.win.SetChild(&content.Widget)
	w.addKeys()
	closing := func(gtk.Window) bool {
		w.Close()
		return true // Run destroys it
	}
	w.win.ConnectCloseRequest(&closing)
	changed := func(gobject.Object, uintptr) { w.measure() } // the scale may have
	realized := func(gtk.Widget) { w.win.GetSurface().ConnectNotify(&changed) }
	w.win.ConnectRealize(&realized)
	script.SetStorageDir(script.StorageDir())
	w.b = app.New(w, w.view, w.addr, w.list, browser.OpenHistory(browser.HistoryPath()), fetch.New())
	w.view.Focus()
	return w, nil
}

// measure takes the size of the page and the scale.
func (w *Window) measure() {
	device := 1.0
	if s := w.win.GetSurface(); s != nil {
		device = s.GetScale()
	}
	scale := device
	if dpi := textDPI(); dpi > 0 {
		scale *= dpi / 96
	}
	width := math.Round(float64(w.view.area.GetWidth()) * device)
	height := math.Round(float64(w.view.area.GetHeight()) * device)
	if device != w.device || scale != w.scale || width != w.view.W || height != w.view.H {
		w.device, w.scale, w.view.W, w.view.H = device, scale, width, height
		w.resized = true
		w.b.Sug.Hide()
		w.redraw()
	}
}

// textDPI returns the size of text in the settings of the desktop, 96 when
// it is not changed, or 0 when it is unknown.
func textDPI() float64 {
	s := gtk.SettingsGetDefault()
	if s == nil {
		return 0
	}
	// GetPropertyGtkXftDpi takes the number for one of another size.
	var v gobject.Value
	v.Init(gobject.TypeIntVal)
	defer v.Unset()
	s.GetProperty("gtk-xft-dpi", &v)
	return float64(v.GetInt()) / 1024
}

// pixel returns the pixel of the screen at v in the window.
func (w *Window) pixel(v float64) float64 { return math.Floor(v * w.device) }

// redraw draws the page again, once for all that changes before that.
func (w *Window) redraw() {
	if !w.drawing {
		w.drawing = true
		const beforeRedraw = 110 // GTK draws at 120, after events at 0
		glib.IdleAddFull(beforeRedraw, &w.onFrame, 0, nil)
	}
}

// frame lays out the page when the size changed, and draws it.
func (w *Window) frame() {
	if w.resized {
		w.resized = false
		w.strip.reveals = true
		w.strip.layout()
		w.b.Render(true)
	}
	w.drawing = false
	w.view.draw()
}

// showStatus shows what there is to tell in the bottom left corner.
func (w *Window) showStatus() {
	text := w.status
	if text == "" || text == "Done" {
		text = w.download
	}
	w.label.SetText(" " + text + " ")
	w.label.SetVisible(text != "")
}

// ---- app.Window ----

// Post implements app.Window.
func (w *Window) Post(f func()) {
	w.mu.Lock()
	w.queue = append(w.queue, f)
	first := len(w.queue) == 1
	w.mu.Unlock()
	if first {
		glib.IdleAddFull(0, &w.onPost, 0, nil)
	}
}

func (w *Window) runPosted() {
	w.mu.Lock()
	q := w.queue
	w.queue = nil
	w.mu.Unlock()
	for _, f := range q {
		if w.quit {
			return
		}
		f()
	}
}

// RenderSoon implements app.Window. Calls while it waits do not make it
// wait longer, so that what changes all the time, as an animation, shows.
func (w *Window) RenderSoon() {
	const wait = 120 * time.Millisecond
	if w.renderSoon {
		return
	}
	w.renderSoon = true
	render := func() {
		w.renderSoon = false
		w.b.RenderLoaded()
	}
	if w.render == nil {
		w.render = time.AfterFunc(wait, func() { w.Post(render) })
	} else {
		w.render.Reset(wait)
	}
}

// Fonts implements app.Window.
func (w *Window) Fonts() engine.FontSource { return w.fonts }

// Scale implements app.Window.
func (w *Window) Scale() float64 { return w.scale }

// SetTitle implements app.Window.
func (w *Window) SetTitle(s string) { w.win.SetTitle(s) }

// SetStatus implements app.Window.
func (w *Window) SetStatus(s string) {
	w.status = s
	w.showStatus()
	if w.statusTimer != nil {
		w.statusTimer.Stop()
	}
	// It is over the page: what is not about a link under the mouse or a
	// page that loads goes after a moment.
	w.statusTimer = time.AfterFunc(3*time.Second, func() {
		w.Post(func() {
			if w.status == s && w.view.hover == nil && !w.loading {
				w.status = ""
				w.showStatus()
			}
		})
	})
}

// SetDownloadStatus implements app.Window.
func (w *Window) SetDownloadStatus(s string) {
	w.download = s
	w.showStatus()
}

// ask shows a dialog until a button is chosen and returns which one; -1 or
// the last one when it is closed.
func (w *Window) ask(title, text string, buttons ...string) int {
	d := gtk.NewAlertDialog("")
	defer d.Unref()
	d.SetMessage(title)
	d.SetDetail(text)
	d.SetButtons(buttons)
	d.SetDefaultButton(0)
	d.SetCancelButton(int32(len(buttons) - 1))
	chosen, done := -1, false
	w.answer = func(result uintptr) {
		done = true
		if i, err := d.ChooseFinish(&gio.AsyncResultBase{Ptr: result}); err == nil {
			chosen = int(i)
		}
	}
	d.Choose(w.win, nil, &w.onAnswer, 0)
	for !done && !w.quit {
		glib.MainContextDefault().Iteration(true)
	}
	return chosen
}

// ShowError implements app.Window.
func (w *Window) ShowError(text string) { w.ask(app.Name, text, "Close") }

// Confirm implements app.Window.
func (w *Window) Confirm(title, text string) bool { return w.ask(title, text, "Yes", "No") == 0 }

// About implements app.Window.
func (w *Window) About() {
	w.ask(app.Name+" "+w.version, "A small web browser.\n"+repoURL, "Close")
}

// CheckForUpdates implements app.Window: it opens the page of the releases.
func (w *Window) CheckForUpdates() { w.OpenExternal(repoURL + "/releases/latest") }

// CopyText implements app.Window.
func (w *Window) CopyText(s string) { w.win.GetClipboard().SetText(s) }

// OpenExternal implements app.Window.
func (w *Window) OpenExternal(target string) bool { return run("xdg-open", target) }

// OpenWindow implements app.Window.
func (w *Window) OpenWindow(u string) {
	if exe, err := os.Executable(); err == nil {
		run(exe, u)
	}
}

// run starts a program, which goes on when this one ends.
func run(name string, args ...string) bool {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		slog.Warn("starting", "program", name, "err", err)
		return false
	}
	go cmd.Wait()
	return true
}

// Close implements app.Window.
func (w *Window) Close() {
	w.quit = true
	w.loop.Quit()
}
