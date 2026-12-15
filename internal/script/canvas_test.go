package script

import "testing"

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
