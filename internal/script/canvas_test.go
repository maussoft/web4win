package script

import (
	"image"
	"testing"

	"github.com/maussoft/web4win/internal/engine"
	"github.com/maussoft/web4win/internal/fetch"
	"github.com/maussoft/web4win/internal/raster"
)

func TestCanvas(t *testing.T) {
	p, _ := page(t, `<!doctype html><canvas id=c width=20 height=10></canvas><script>
var ctx = c.getContext('2d');
var px = (x, y) => [...ctx.getImageData(x, y, 1, 1).data].join(',');
</script>`, "http://example.test/")
	for _, c := range [][2]string{
		{`ctx === c.getContext('2d') && ctx.canvas === c && c.getContext('webgl') === null`, "true"},
		{`px(0, 0)`, "0,0,0,0"},
		{`ctx.fillStyle = 'red'; ctx.fillRect(0, 0, 10, 10); px(5, 5) + ' ' + px(15, 5)`, "255,0,0,255 0,0,0,0"},
		{`ctx.fillStyle = 'nonsense'; ctx.fillStyle`, "red"},
		{`ctx.save(); ctx.translate(10, 0); ctx.fillStyle = 'rgba(0, 0, 255, 0.5)'; ctx.fillRect(0, 0, 10, 10); ctx.restore(); px(15, 5) + ' ' + ctx.fillStyle`, "0,0,255,128 red"},
		{`ctx.clearRect(0, 0, 20, 10); ctx.beginPath(); ctx.arc(10, 5, 4, 0, Math.PI * 2); ctx.fill(); px(10, 5) + ' ' + px(1, 1)`, "255,0,0,255 0,0,0,0"},
		{`ctx.clearRect(0, 0, 20, 10); ctx.strokeStyle = '#0f0'; ctx.lineWidth = 2; ctx.beginPath(); ctx.moveTo(0, 5); ctx.lineTo(20, 5); ctx.stroke(); px(10, 5) + ' ' + px(10, 1)`, "0,255,0,255 0,0,0,0"},
		{`var d = ctx.createImageData(1, 1); d.data.set([1, 2, 3, 255]); ctx.putImageData(d, 3, 3); px(3, 3)`, "1,2,3,255"},
		{`var o = document.createElement('canvas'); o.width = 2; o.height = 2; var oc = o.getContext('2d'); oc.fillStyle = 'blue'; oc.fillRect(0, 0, 2, 2);
ctx.clearRect(0, 0, 20, 10); ctx.drawImage(o, 4, 4, 4, 4); px(6, 6) + ' ' + px(2, 2)`, "0,0,255,255 0,0,0,0"},
		{`c.toDataURL().slice(0, 22)`, "data:image/png;base64,"},
		{`var p = new Path2D(); p.rect(0, 0, 2, 2); ctx.isPointInPath(p, 1, 1) + ',' + ctx.isPointInPath(p, 5, 5)`, "true,false"},
		{`ctx.measureText('abcd').width > 0`, "true"},
		{`ctx.fillRect(0, 0, 20, 10); c.width = 20; px(1, 1)`, "0,0,0,0"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
	if c := p.canvases[p.doc.Root.LastChild.LastChild.FirstChild]; c == nil || c.dirty {
		t.Errorf("the document did not get the canvas: %v", c)
	}
}

// fontHost is a host with fonts, which draw the text of canvases.
type fontHost struct{ *host }

func (fontHost) Fonts() engine.FontSource { return &raster.Fonts{} }

func TestCanvasPaint(t *testing.T) {
	p, _ := page(t, `<!doctype html><canvas id=c width=40 height=20></canvas><script>
var ctx = c.getContext('2d');
var px = (x, y) => [...ctx.getImageData(x, y, 1, 1).data].join(',');
var reset = () => { c.width = 40; };
</script>`, "http://example.test/")
	for _, c := range [][2]string{
		// Gradients.
		{`reset(); var g = ctx.createLinearGradient(0, 0, 40, 0); g.addColorStop(0, 'red'); g.addColorStop(1, 'blue'); ctx.fillStyle = g; ctx.fillRect(0, 0, 40, 20); px(0, 5) + ' ' + px(39, 5)`, "252,0,3,255 3,0,252,255"},
		{`var m = ctx.getImageData(20, 5, 1, 1).data; m[0] > 100 && m[0] < 155 && m[2] > 100 && m[2] < 155`, "true"},
		{`reset(); var g = ctx.createRadialGradient(20, 10, 0, 20, 10, 10); g.addColorStop(0, 'lime'); g.addColorStop(1, 'black'); ctx.fillStyle = g; ctx.fillRect(0, 0, 40, 20); ctx.getImageData(20, 10, 1, 1).data[1] > 220 && ctx.getImageData(25, 10, 1, 1).data[1] < 160 && px(0, 0)`, "0,0,0,255"},
		{`reset(); var g = ctx.createConicGradient(0, 20, 10); g.addColorStop(0, 'red'); g.addColorStop(0.5, 'red'); g.addColorStop(0.5, 'blue'); g.addColorStop(1, 'blue'); ctx.fillStyle = g; ctx.fillRect(0, 0, 40, 20); px(30, 15) + ' ' + px(10, 5)`, "255,0,0,255 0,0,255,255"},
		{`try { ctx.createLinearGradient(0, 0, 1, 0).addColorStop(2, 'red') } catch (e) { e.name }`, "IndexSizeError"},
		// Patterns.
		{`reset(); var o = document.createElement('canvas'); o.width = 2; o.height = 2; var oc = o.getContext('2d'); oc.fillStyle = 'red'; oc.fillRect(0, 0, 1, 2); oc.fillStyle = 'blue'; oc.fillRect(1, 0, 1, 2);
ctx.fillStyle = ctx.createPattern(o, 'repeat'); ctx.fillRect(0, 0, 40, 20); px(10, 3) + ' ' + px(11, 3)`, "255,0,0,255 0,0,255,255"},
		{`reset(); ctx.fillStyle = ctx.createPattern(o, 'no-repeat'); ctx.fillRect(0, 0, 40, 20); px(1, 1) + ' ' + px(5, 5)`, "0,0,255,255 0,0,0,0"},
		{`try { ctx.createPattern(o, 'diagonal') } catch (e) { e.name }`, "SyntaxError"},
		// Clipping and fill rules.
		{`reset(); ctx.beginPath(); ctx.rect(0, 0, 10, 10); ctx.clip(); ctx.fillStyle = 'red'; ctx.fillRect(0, 0, 40, 20); px(5, 5) + ' ' + px(15, 5)`, "255,0,0,255 0,0,0,0"},
		{`reset(); ctx.save(); ctx.beginPath(); ctx.rect(0, 0, 10, 10); ctx.clip(); ctx.restore(); ctx.fillRect(0, 0, 40, 20); px(15, 15)`, "0,0,0,255"},
		{`reset(); ctx.beginPath(); ctx.rect(0, 0, 20, 20); ctx.rect(5, 5, 10, 10); ctx.fill('evenodd'); px(2, 2) + ' ' + px(10, 10)`, "0,0,0,255 0,0,0,0"},
		{`reset(); ctx.beginPath(); ctx.rect(0, 0, 20, 20); ctx.rect(5, 5, 10, 10); ctx.fill(); px(10, 10)`, "0,0,0,255"},
		{`ctx.isPointInPath(10, 10, 'evenodd') + ',' + ctx.isPointInPath(10, 10)`, "false,true"},
		// Line dashes.
		{`reset(); ctx.setLineDash([4, 4]); ctx.lineWidth = 2; ctx.beginPath(); ctx.moveTo(0, 5); ctx.lineTo(40, 5); ctx.stroke(); px(2, 5) + ' ' + px(6, 5) + ' ' + px(10, 5)`, "0,0,0,255 0,0,0,0 0,0,0,255"},
		{`reset(); ctx.lineDashOffset = 4; ctx.setLineDash([4, 4]); ctx.beginPath(); ctx.moveTo(0, 5); ctx.lineTo(40, 5); ctx.stroke(); px(2, 5)`, "0,0,0,0"},
		// Miter joins fill the outer corner.
		{`reset(); ctx.lineWidth = 4; ctx.strokeRect(10, 5, 10, 10); px(8, 3) + ' ' + px(15, 10)`, "0,0,0,255 0,0,0,0"},
		{`ctx.isPointInStroke(10, 10) + ',' + ctx.isPointInStroke(15, 10)`, "false,false"},
		// Shadows.
		{`reset(); ctx.shadowColor = 'blue'; ctx.shadowOffsetX = 20; ctx.fillRect(0, 0, 10, 10); px(5, 5) + ' ' + px(25, 5) + ' ' + px(35, 5)`, "0,0,0,255 0,0,255,255 0,0,0,0"},
		{`reset(); ctx.shadowColor = 'blue'; ctx.shadowBlur = 6; ctx.fillRect(10, 5, 10, 10); var m = ctx.getImageData(22, 10, 1, 1).data; m[2] > 0 && m[3] > 0 && m[3] < 255`, "true"},
		// Composite operations.
		{`reset(); ctx.fillStyle = 'red'; ctx.fillRect(0, 0, 20, 20); ctx.globalCompositeOperation = 'copy'; ctx.fillStyle = 'blue'; ctx.fillRect(10, 0, 20, 20); px(5, 5) + ' ' + px(15, 5)`, "0,0,0,0 0,0,255,255"},
		{`reset(); ctx.fillRect(0, 0, 20, 20); ctx.globalCompositeOperation = 'destination-out'; ctx.fillRect(10, 0, 20, 20); px(5, 5) + ' ' + px(15, 5)`, "0,0,0,255 0,0,0,0"},
		{`reset(); ctx.fillStyle = 'red'; ctx.fillRect(0, 0, 20, 20); ctx.globalCompositeOperation = 'source-in'; ctx.fillStyle = 'blue'; ctx.fillRect(10, 0, 20, 20); px(5, 5) + ' ' + px(15, 5) + ' ' + px(25, 5)`, "0,0,0,0 0,0,255,255 0,0,0,0"},
		{`reset(); ctx.fillStyle = '#800000'; ctx.fillRect(0, 0, 20, 20); ctx.globalCompositeOperation = 'lighter'; ctx.fillStyle = '#008000'; ctx.fillRect(0, 0, 20, 20); px(5, 5)`, "128,128,0,255"},
		{`reset(); ctx.fillStyle = '#ffff00'; ctx.fillRect(0, 0, 20, 20); ctx.globalCompositeOperation = 'multiply'; ctx.fillStyle = '#00ffff'; ctx.fillRect(0, 0, 20, 20); px(5, 5)`, "0,255,0,255"},
		{`ctx.globalCompositeOperation = 'nonsense'; ctx.globalCompositeOperation`, "multiply"},
		// Global alpha and clearRect under a transform.
		{`reset(); ctx.globalAlpha = 0.5; ctx.fillRect(0, 0, 10, 10); px(5, 5)`, "0,0,0,128"},
		{`reset(); ctx.fillRect(0, 0, 40, 20); ctx.translate(20, 0); ctx.clearRect(0, 0, 10, 10); px(25, 5) + ' ' + px(5, 5)`, "0,0,0,0 0,0,0,255"},
		// Path2D of SVG path data.
		{`reset(); ctx.fill(new Path2D('M0 0h10v10h-10z')); px(5, 5) + ' ' + px(15, 5)`, "0,0,0,255 0,0,0,0"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}

func TestCanvasText(t *testing.T) {
	doc := engine.ParseString(`<!doctype html><canvas id=c width=100 height=40></canvas><script>
var ctx = c.getContext('2d');
var ink = (x0, x1) => { var d = ctx.getImageData(x0, 0, x1 - x0, 40).data, n = 0; for (var i = 3; i < d.length; i += 4) n += d[i] > 0; return n; };
</script>`, "http://example.test/")
	h := fontHost{&host{queue: make(chan func(), 1000)}}
	p := New(doc, h, fetch.New())
	t.Cleanup(p.Close)
	p.Start()
	for _, c := range [][2]string{
		{`ctx.font = '20px sans-serif'; ctx.font`, "20px sans-serif"},
		{`ctx.font = 'nonsense'; ctx.font = 'inherit'; ctx.font`, "20px sans-serif"},
		{`var w = ctx.measureText('Hello').width; w > 30 && w < 70`, "true"},
		{`ctx.measureText('Hello').width > ctx.measureText('Hell').width`, "true"},
		{`ctx.font = '40px sans-serif'; var w2 = ctx.measureText('Hello').width; ctx.font = '20px sans-serif'; Math.abs(w2 - 2 * w) < 1`, "true"},
		{`var m = ctx.measureText('H'); m.actualBoundingBoxAscent > 10 && m.actualBoundingBoxAscent < 20 && m.actualBoundingBoxDescent < 1 && m.fontBoundingBoxAscent > 0`, "true"},
		{`ctx.measureText('H') instanceof TextMetrics`, "true"},
		{`ctx.fillText('Hello', 0, 30); ink(0, 50) > 50 && ink(60, 100) === 0`, "true"},
		{`c.width = 100; ctx.font = '20px sans-serif'; ctx.textAlign = 'right'; ctx.fillText('Hi', 100, 30); ink(0, 70) === 0 && ink(70, 100) > 20`, "true"},
		{`c.width = 100; ctx.font = '20px sans-serif'; ctx.textAlign = 'center'; ctx.textBaseline = 'top'; ctx.fillText('Hi', 50, 0); ink(0, 30) === 0 && ink(40, 60) > 20`, "true"},
		{`c.width = 100; ctx.font = '20px sans-serif'; ctx.fillText('Hello world', 0, 30, 20); ink(22, 100) === 0 && ink(0, 22) > 20`, "true"},
		{`c.width = 100; ctx.font = '20px sans-serif'; ctx.strokeText('O', 10, 30); ink(0, 100) > 10`, "true"},
		{`c.width = 100; ctx.font = '20px sans-serif'; ctx.direction = 'rtl'; ctx.fillText('Hi', 100, 30); ink(70, 100) > 20`, "true"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s: got %q, want %q", c[0], got, c[1])
		}
	}
}

// TestCanvasTaint checks that an image of another origin drawn without
// CORS keeps scripts from reading the pixels of the canvas.
func TestCanvasTaint(t *testing.T) {
	p, _ := page(t, `<canvas id=c width=4 height=4></canvas><img id=same src="/i.png"><img id=other src="http://other.test/i.png"><img id=cors crossorigin src="http://other.test/i.png">`, "http://example.test/")
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	p.doc.SetImage("http://example.test/i.png", img)
	p.doc.SetImage("http://other.test/i.png", img)
	p.doc.SetImage(engine.WithCORS("http://other.test/i.png", "anonymous"), img)
	for _, c := range [][2]string{
		{`var ctx = document.getElementById('c').getContext('2d'); ctx.drawImage(document.getElementById('same'), 0, 0); ctx.getImageData(0, 0, 1, 1).data.length`, "4"},
		{`ctx.drawImage(document.getElementById('cors'), 0, 0); ctx.getImageData(0, 0, 1, 1).data.length`, "4"},
		{`ctx.drawImage(document.getElementById('other'), 0, 0); try { ctx.getImageData(0, 0, 1, 1); 'read' } catch (e) { e.name }`, "SecurityError"},
		{`try { document.getElementById('c').toDataURL(); 'read' } catch (e) { e.name }`, "SecurityError"},
	} {
		if got := eval(t, p, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}
