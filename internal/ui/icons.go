//go:build windows

package ui

import (
	"image"
	"image/color"
	"unsafe"

	"github.com/maussoft/web4win/internal/icons"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

const (
	bcmSetImageList       = 0x1602 // BCM_SETIMAGELIST
	buttonImageListCenter = 4      // BUTTON_IMAGELIST_ALIGN_CENTER
)

var (
	iconColor     = color.RGBA{0x21, 0x21, 0x21, 0xff}
	iconColorGrey = color.RGBA{0xa0, 0xa0, 0xa0, 0xff}
)

// buttonImageList is BUTTON_IMAGELIST.
type buttonImageList struct {
	himl   win.HIMAGELIST
	margin win.RECT
	align  uint32
}

// buttonIcons are the image lists of the toolbar icons, by name, made once
// per DPI and kept for the life of the program.
var buttonIcons = map[string]win.HIMAGELIST{}

// setButtonIcon shows a Fluent icon on a button, in place of its text. The
// image list has one image per button state (normal, hot, pressed,
// disabled, defaulted, stylus hot), so a disabled button shows it grey.
func setButtonIcon(b *ui.Button, name string) {
	size := max(20, ui.DpiX(20))
	h, ok := buttonIcons[name]
	if !ok {
		var err error
		h, err = win.ImageListCreate(size, size, co.ILC_COLOR32, 6, 0)
		if err != nil {
			return
		}
		for i := range 6 {
			c := iconColor
			if i == 3 {
				c = iconColorGrey
			}
			img, err := icons.Render(name, size, c)
			if err != nil {
				img = image.NewRGBA(image.Rect(0, 0, size, size))
			}
			if hbmp := bitmapFromImage(img); hbmp != 0 {
				h.Add(win.HBITMAP(hbmp), 0)
				procDeleteObject.Call(hbmp)
			}
		}
		buttonIcons[name] = h
	}
	bil := buttonImageList{himl: h, align: buttonImageListCenter}
	sendMessage(uintptr(b.Hwnd()), bcmSetImageList, 0, uintptr(unsafe.Pointer(&bil)))
	b.Hwnd().InvalidateRect(nil, true)
}

// bitmapFromImage makes a 32-bit top-down DIB section from an image.RGBA
// for an image list, which wants straight alpha: the premultiplied colours
// are divided by alpha, or the antialiased edges turn dark.
func bitmapFromImage(img *image.RGBA) uintptr {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	type bitmapInfoHeader struct {
		size                       uint32
		width, height              int32
		planes, bitCount           uint16
		compression, sizeImage     uint32
		xPelsPerMeter, yPelsPerMtr int32
		clrUsed, clrImportant      uint32
	}
	bih := bitmapInfoHeader{width: int32(w), height: -int32(h), planes: 1, bitCount: 32}
	bih.size = uint32(unsafe.Sizeof(bih))
	var bits unsafe.Pointer
	hbmp, _, _ := procCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bih)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 {
		return 0
	}
	dst := unsafe.Slice((*byte)(bits), w*h*4)
	for i := range w * h {
		a := uint32(img.Pix[i*4+3])
		straight := func(c uint8) uint8 {
			if a == 0 {
				return 0
			}
			return uint8(min(255, (uint32(c)*255+a/2)/a))
		}
		dst[i*4+0] = straight(img.Pix[i*4+2])
		dst[i*4+1] = straight(img.Pix[i*4+1])
		dst[i*4+2] = straight(img.Pix[i*4+0])
		dst[i*4+3] = uint8(a)
	}
	return hbmp
}
