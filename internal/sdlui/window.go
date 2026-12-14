//go:build linux

// Package sdlui is the window on Linux, with SDL. It shows the pages of
// package app, which package raster draws in software; SDL gives the
// window, the keyboard, the mouse and the clipboard. There is no address
// bar, tab strip or menu yet, and no text in form fields.
package sdlui

import (
	"fmt"
	"image"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/Zyko0/go-sdl3/sdl"
	"github.com/maussoft/web4win/internal/app"
	"github.com/maussoft/web4win/internal/browser"
	"github.com/maussoft/web4win/internal/css"
	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/raster"
)

const repoURL = "https://github.com/maussoft/web4win"

// Window is the browser window. All of it runs on the thread that calls
// Run, except Post.
type Window struct {
	win     *sdl.Window
	r       *sdl.Renderer
	b       *app.Browser
	view    *view
	fonts   *raster.Fonts
	version string
	scale   float64 // device pixels per CSS pixel
	density float64 // device pixels per unit of the mouse

	page, label texture // the page, and the status over it
	hand, arrow *sdl.Cursor
	handShown   bool
	status      string // shown at the bottom, over the page
	statusTimer *time.Timer
	loading     bool // the page of the active tab
	download    string
	labelText   string // what label has

	dirty   bool // draw the window again
	resized bool // lay out the page again
	quit    bool
	render  *time.Timer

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
	w.loop()
	w.b.Shutdown()
	w.win.Destroy()
	return 0
}

// open makes the window, without a tab.
func open(version string) (*Window, error) {
	if err := loadSDL(); err != nil {
		return nil, err
	}
	sdl.SetAppMetadata(app.Name, version, "com.maussoft.web4win")
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		return nil, err
	}
	w := &Window{version: version, fonts: &raster.Fonts{}, scale: 1, density: 1, dirty: true}
	if dir, err := os.UserCacheDir(); err != nil {
		slog.Warn("fonts", "err", err)
	} else if w.fonts.System, err = raster.LoadSystemFonts(filepath.Join(dir, "web4win")); err != nil {
		slog.Warn("fonts", "err", err) // the Go fonts are used
	}
	var err error
	w.win, w.r, err = sdl.CreateWindowAndRenderer(app.Name, 1100, 760, sdl.WINDOW_RESIZABLE|sdl.WINDOW_HIGH_PIXEL_DENSITY)
	if err != nil {
		return nil, err
	}
	w.win.SetMinimumSize(320, 200)
	w.r.SetVSync(1)
	w.r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	w.hand, _ = sdl.CreateSystemCursor(sdl.SYSTEM_CURSOR_POINTER)
	w.arrow, _ = sdl.CreateSystemCursor(sdl.SYSTEM_CURSOR_DEFAULT)
	w.view = &view{w: w}
	w.measure()
	if k := w.scale / w.density; k > 1 {
		// Where a window is not scaled by itself, as on X11.
		w.win.SetSize(int32(1100*k), int32(760*k))
		w.win.SetPosition(sdl.WINDOWPOS_CENTERED, sdl.WINDOWPOS_CENTERED)
		w.win.Sync()
		w.measure()
	}
	w.b = app.New(w, w.view, &address{}, noList{}, browser.OpenHistory(browser.HistoryPath()), fetch.New())
	return w, nil
}

// measure takes the size and scale of the window.
func (w *Window) measure() {
	if s, err := w.win.DisplayScale(); err == nil && s > 0 {
		w.scale = float64(s)
	}
	if d, err := w.win.PixelDensity(); err == nil && d > 0 {
		w.density = float64(d)
	}
	if x, y, err := w.win.SizeInPixels(); err == nil {
		w.view.resize(int(x), int(y))
	}
}

// loop handles events, and the work that Post wakes it for, until the
// window closes. It draws once for all that waits.
func (w *Window) loop() {
	for !w.quit {
		var e sdl.Event
		if err := sdl.WaitEvent(&e); err != nil {
			slog.Error("events", "err", err)
			return
		}
		w.handle(&e)
		for !w.quit && sdl.PollEvent(&e) {
			w.handle(&e)
		}
		w.runPosted()
		if !w.quit {
			w.update()
		}
	}
}

// update lays out the page when the size changed and draws the window when
// anything did.
func (w *Window) update() {
	if w.resized {
		w.resized = false
		w.b.Render(true)
		w.dirty = true
	}
	if w.view.hand != w.handShown {
		w.handShown = w.view.hand
		if w.handShown {
			sdl.SetCursor(w.hand)
		} else {
			sdl.SetCursor(w.arrow)
		}
	}
	if w.dirty {
		w.dirty = false
		if err := w.draw(); err != nil {
			slog.Error("drawing", "err", err)
		}
	}
}

func (w *Window) handle(e *sdl.Event) {
	px := func(v float32) float64 { return math.Floor(float64(v) * w.density) }
	switch e.Type {
	case sdl.EVENT_QUIT, sdl.EVENT_WINDOW_CLOSE_REQUESTED:
		w.quit = true
	case sdl.EVENT_WINDOW_PIXEL_SIZE_CHANGED, sdl.EVENT_WINDOW_DISPLAY_SCALE_CHANGED:
		w.measure()
		w.resized = true
	case sdl.EVENT_WINDOW_EXPOSED:
		w.dirty = true
	case sdl.EVENT_WINDOW_MOUSE_LEAVE:
		if !w.view.pressed && !w.view.thumb {
			w.view.updateHover(-1, -1)
		}
	case sdl.EVENT_KEY_DOWN:
		k := e.KeyboardEvent()
		w.key(chordOf(k.Key, k.Mod))
	case sdl.EVENT_MOUSE_MOTION:
		m := e.MouseMotionEvent()
		w.view.mouseMove(px(m.X), px(m.Y))
	case sdl.EVENT_MOUSE_WHEEL:
		m := e.MouseWheelEvent()
		w.wheel(m, sdl.GetModState())
	case sdl.EVENT_MOUSE_BUTTON_DOWN:
		if m := e.MouseButtonEvent(); m.Button == uint8(sdl.BUTTON_LEFT) {
			sdl.CaptureMouse(true)
			w.view.mouseDown(px(m.X), px(m.Y))
		}
	case sdl.EVENT_MOUSE_BUTTON_UP:
		m := e.MouseButtonEvent()
		x, y := px(m.X), px(m.Y)
		switch sdl.MouseButtonFlags(m.Button) {
		case sdl.BUTTON_LEFT:
			sdl.CaptureMouse(false)
			c := chordOf(0, sdl.GetModState())
			w.view.mouseUp(x, y, c.ctrl, c.shift)
		case sdl.BUTTON_MIDDLE:
			if l := w.view.LinkAt(x, y); l != nil && x < w.view.W {
				w.b.ClickLink(l, app.LinkNewTab)
			}
		case sdl.BUTTON_X1:
			w.b.Run(app.CmdBack)
		case sdl.BUTTON_X2:
			w.b.Run(app.CmdForward)
		}
	}
}

func (w *Window) key(c chord) {
	if cmd, ok := commands[c]; ok {
		w.b.Run(cmd)
	} else if k, ok := scrollKeys[c]; ok {
		w.view.scrollBy(w.view.KeyDelta(k, w.view.lineStep()))
	}
}

func (w *Window) wheel(m *sdl.MouseWheelEvent, mod sdl.Keymod) {
	if c := chordOf(0, mod); c.ctrl {
		if m.Y > 0 {
			w.b.Zoom(1)
		} else if m.Y < 0 {
			w.b.Zoom(-1)
		}
		return
	} else if c.shift && m.X == 0 {
		w.view.scrollBy(-3*w.view.lineStep()*float64(m.Y), 0)
		return
	}
	step := 3 * w.view.lineStep()
	w.view.scrollBy(math.Round(step*float64(m.X)), math.Round(-step*float64(m.Y)))
	w.view.updateHover(math.Floor(float64(m.MouseX)*w.density), math.Floor(float64(m.MouseY)*w.density))
}

// ---- drawing ----

// draw draws the window.
func (w *Window) draw() error {
	if err := w.compose(); err != nil {
		return err
	}
	return w.r.Present()
}

func (w *Window) compose() error {
	w.r.SetDrawColor(255, 255, 255, 255)
	if err := w.r.Clear(); err != nil {
		return err
	}
	if err := w.view.draw(w.r); err != nil {
		return err
	}
	return w.drawStatus()
}

// drawStatus draws the status in the bottom left corner, while there is
// something to tell.
func (w *Window) drawStatus() error {
	text := w.status
	if text == "Done" {
		text = ""
	}
	if w.download != "" && text == "" {
		text = w.download
	}
	if text == "" || w.view.W < 50 {
		return nil
	}
	if key := fmt.Sprint(text, w.scale, w.view.W); key != w.labelText {
		if err := w.label.update(w.r, w.statusImage(text)); err != nil {
			return err
		}
		w.labelText = key
	}
	return w.label.draw(w.r, 0, w.view.H-float64(w.label.h))
}

// statusImage draws the status text on a gray background.
func (w *Window) statusImage(text string) *image.RGBA {
	f := w.fonts.Font(engine.FontDesc{Family: []string{"sans-serif"}, Size: 12 * w.scale, Weight: 400})
	padX, padY := math.Round(8*w.scale), math.Round(3*w.scale)
	room := w.view.W*0.8 - 2*padX
	if f.Width(text) > room {
		rs := []rune(text)
		for len(rs) > 0 && f.Width(string(rs)+"…") > room {
			rs = rs[:len(rs)-1]
		}
		text = string(rs) + "…"
	}
	tw, th := math.Ceil(f.Width(text))+2*padX, math.Ceil(f.Ascent()+f.Descent())+2*padY
	p := &engine.Page{W: tw, H: th, Background: css.Color{R: 0xe8, G: 0xea, B: 0xed, A: 255}, Ops: []engine.Op{
		{Kind: engine.OpText, X: padX, Y: padY + math.Round(f.Ascent()), Text: text, Font: f, Color: css.Color{R: 0x30, G: 0x32, B: 0x38, A: 255}},
	}}
	return raster.Paint(p, int(tw), int(th), 0)
}

// texture is an image on the screen.
type texture struct {
	t    *sdl.Texture
	w, h int
}

// update changes the image.
func (t *texture) update(r *sdl.Renderer, img *image.RGBA) error {
	if w, h := img.Rect.Dx(), img.Rect.Dy(); t.t == nil || t.w != w || t.h != h {
		if t.t != nil {
			t.t.Destroy()
			t.t = nil
		}
		// Bytes of red, green, blue and alpha, as in image.RGBA.
		n, err := r.CreateTexture(sdl.PIXELFORMAT_RGBA32, sdl.TEXTUREACCESS_STREAMING, w, h)
		if err != nil {
			return err
		}
		n.SetScaleMode(sdl.SCALEMODE_NEAREST)
		n.SetBlendMode(sdl.BLENDMODE_NONE)
		t.t, t.w, t.h = n, w, h
	}
	return t.t.Update(nil, img.Pix, int32(img.Stride))
}

func (t *texture) draw(r *sdl.Renderer, x, y float64) error {
	return r.RenderTexture(t.t, nil, &sdl.FRect{X: float32(x), Y: float32(y), W: float32(t.w), H: float32(t.h)})
}

// ---- app.Window ----

// Post implements app.Window.
func (w *Window) Post(f func()) {
	w.mu.Lock()
	w.queue = append(w.queue, f)
	first := len(w.queue) == 1
	w.mu.Unlock()
	if first {
		sdl.PushEvent(&sdl.Event{Type: sdl.EVENT_USER})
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

// RenderSoon implements app.Window.
func (w *Window) RenderSoon() {
	const wait = 120 * time.Millisecond
	if w.render == nil {
		w.render = time.AfterFunc(wait, func() { w.Post(w.b.RenderLoaded) })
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
	w.dirty = w.dirty || s != w.status
	w.status = s
	if w.statusTimer != nil {
		w.statusTimer.Stop()
	}
	// It is over the page: what is not about a link under the mouse or a
	// page that loads goes after a moment.
	w.statusTimer = time.AfterFunc(3*time.Second, func() {
		w.Post(func() {
			if w.status == s && w.view.hover == nil && !w.loading {
				w.status, w.dirty = "", true
			}
		})
	})
}

// SetDownloadStatus implements app.Window.
func (w *Window) SetDownloadStatus(s string) {
	w.dirty = w.dirty || s != w.download
	w.download = s
}

// SetButtons implements app.Window. There are no buttons yet.
func (w *Window) SetButtons(back, forward, loading bool) { w.loading = loading }

// TabsChanged implements app.Window. There is no tab strip yet.
func (w *Window) TabsChanged() {}

// ShowMenu implements app.Window. There are no menus yet.
func (w *Window) ShowMenu() {}

// ChooseOption implements app.Window. There are no menus yet.
func (w *Window) ChooseOption(*engine.Control, []app.MenuItem) int { return -1 }

// ShowError implements app.Window.
func (w *Window) ShowError(text string) {
	sdl.ShowSimpleMessageBox(sdl.MESSAGEBOX_ERROR, app.Name, text, w.win)
}

// Confirm implements app.Window.
func (w *Window) Confirm(title, text string) bool {
	id, err := sdl.ShowMessageBox(&sdl.MessageBoxData{Flags: sdl.MESSAGEBOX_INFORMATION, Window: w.win, Title: title, Message: text,
		Buttons: []sdl.MessageBoxButtonData{
			{Flags: sdl.MESSAGEBOX_BUTTON_ESCAPEKEY_DEFAULT, ButtonID: 0, Text: "No"},
			{Flags: sdl.MESSAGEBOX_BUTTON_RETURNKEY_DEFAULT, ButtonID: 1, Text: "Yes"},
		}})
	return err == nil && id == 1
}

// About implements app.Window.
func (w *Window) About() {
	sdl.ShowSimpleMessageBox(sdl.MESSAGEBOX_INFORMATION, "About "+app.Name,
		app.Name+" "+w.version+"\nA web browser without JavaScript.\n"+repoURL, w.win)
}

// CheckForUpdates implements app.Window: it opens the page of the releases.
func (w *Window) CheckForUpdates() { w.OpenExternal(repoURL + "/releases/latest") }

// CopyText implements app.Window.
func (w *Window) CopyText(s string) { sdl.SetClipboardText(s) }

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
func (w *Window) Close() { w.quit = true }

// address keeps the text of the address bar, which is not shown yet.
type address struct{ text string }

func (a *address) Text() string     { return a.text }
func (a *address) SetText(s string) { a.text = s }
func (a *address) SelectAll()       {}
func (a *address) CaretToEnd()      {}
func (a *address) Focus()           {}
func (a *address) Focused() bool    { return false }

// noList is the list under the address bar, which is not there yet.
type noList struct{}

func (noList) Show()         {}
func (noList) Hide()         {}
func (noList) Visible() bool { return false }
func (noList) Redraw()       {}
