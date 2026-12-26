package browser

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// gallery serves pages, and an image of one color for each path such as /blue.png, after a
// while where the query says so.
func gallery(t *testing.T, pages map[string]string) *httptest.Server {
	hold := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if page, ok := pages[r.URL.Path]; ok {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!DOCTYPE html><title>A page</title><style>body { margin: 0 } img { display: block }</style>`+page)
			return
		}
		switch r.URL.RawQuery {
		case "late":
			time.Sleep(1500 * time.Millisecond)
		case "never":
			select {
			case <-r.Context().Done():
			case <-hold:
			}
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, 200, 100))
		for i := range img.Pix {
			img.Pix[i] = 255
		}
		if r.URL.Path == "/blue.png" {
			for i := 0; i < len(img.Pix); i += 4 {
				img.Pix[i], img.Pix[i+1] = 0, 0
			}
		}
		w.Header().Set("Content-Type", "image/png")
		png.Encode(w, img)
	}))
	t.Cleanup(s.Close)
	t.Cleanup(func() { close(hold) })
	return s
}

func shot(t *testing.T, b *Browser, raw string, with func(*scrape.Options)) (*scrape.Picture, image.Image) {
	t.Helper()
	o := scrape.Defaults()
	o.Formats, o.Viewport = []string{scrape.Screenshot}, &scrape.Viewport{Width: 800, Height: 600}
	with(&o)
	got, err := b.Show(t.Context(), view(t, raw, o))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(got.Picture.PNG))
	if err != nil {
		t.Fatal(err)
	}
	return got.Picture, img
}

func whole(o *scrape.Options) { o.FullPage = true }

func is(img image.Image, x, y int, want color.RGBA) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return uint8(r>>8) == want.R && uint8(g>>8) == want.G && uint8(b>>8) == want.B
}

var blue, red, green, white = color.RGBA{0, 0, 255, 255}, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 128, 0, 255}, color.RGBA{255, 255, 255, 255}

func TestPictureOfAllThereIs(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	s := gallery(t, map[string]string{
		"/lazy": `<div style="height:5000px"></div><img loading="lazy" src="/blue.png?late" width="200" height="100">
			<div style="height:5000px"></div><div id="later" style="height:100px"></div>
			<script>new IntersectionObserver((seen) => { if (seen[0].isIntersecting) later.innerHTML = '<img src="/blue.png">' }).observe(later)</script>`,
		"/tall": `<div style="position:fixed;top:0;right:0;width:50px;height:50px;background:red"></div>
			<script>for (let i = 0; i < 210; i++) document.write('<div style="height:100px;background:rgb(' + i + ',' + (255 - i) + ',0)"></div>')</script>`,
		"/stuck": `<style>@font-face { font-family: ours; src: url("/tall") } p { font-family: ours }</style><p>A text in it</p>
			<img src="/blue.png?never" width="200" height="100"><img src="/lazy" width="200" height="100">
			<img width="200" height="100"><img src="data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' width='100%' height='100%'/>">`,
	})

	t.Run("images that load when they are scrolled to", func(t *testing.T) {
		got, img := shot(t, b, s.URL+"/lazy", whole)
		if img.Bounds().Dy() != 10200 || !is(img, 100, 5050, blue) || !is(img, 100, 10150, blue) || got.Warning != "" {
			t.Errorf("%v, at 5050 %v, at 10150 %v, %q", img.Bounds(), img.At(100, 5050), img.At(100, 10150), got.Warning)
		}
	})
	t.Run("a page taller than a picture", func(t *testing.T) {
		got, img := shot(t, b, s.URL+"/tall", whole)
		if img.Bounds() != image.Rect(0, 0, 800, 20000) || got.Warning != "the screenshot is of the first 800 by 20000 pixels, and the page has 800 by 21000" {
			t.Errorf("%v, %q", img.Bounds(), got.Warning)
		}
		for y := 50; y < 20000; y += 100 {
			if i := uint8(y / 100); !is(img, 400, y, color.RGBA{i, 255 - i, 0, 255}) {
				t.Fatalf("at %d is %v", y, img.At(400, y))
			}
			if is(img, 790, y-25, red) != (y == 50) {
				t.Fatalf("what stands still in the window is at %d", y)
			}
		}
	})
	t.Run("images and a font that do not come", func(t *testing.T) {
		if got, _ := shot(t, b, s.URL+"/stuck", func(*scrape.Options) {}); got.Warning != "the screenshot lacks images or fonts of the page: 3" {
			t.Errorf("said %q", got.Warning)
		}
	})
}

// Large photographs of fine detail, shown small, are all there and drawn in one way.
func TestPictureOfPhotographs(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	sky := image.NewGray(image.Rect(0, 0, 2400, 2400))
	from := rand.New(rand.NewPCG(1, 1))
	for range 20_000 {
		sky.Pix[from.IntN(len(sky.Pix))] = 255
	}
	var stars bytes.Buffer
	if err := png.Encode(&stars, sky); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".png") {
			w.Header().Set("Content-Type", "image/png")
			w.Write(stars.Bytes())
			return
		}
		w.Header().Set("Content-Type", "text/html")
		for i := range 24 {
			fmt.Fprintf(w, `<img decoding="async" loading="lazy" src="/%d.png" style="width:%dpx;height:95px;object-fit:cover">`, i%6, 140+i%5*11)
			if i%6 == 5 {
				fmt.Fprint(w, `<div style="height:300px"></div>`)
			}
		}
	}))
	t.Cleanup(s.Close)
	first, _ := shot(t, b, s.URL, whole)
	for range 3 {
		if again, _ := shot(t, b, s.URL, whole); !bytes.Equal(first.PNG, again.PNG) {
			t.Fatal("two pictures of the same photographs differ")
		}
	}
}

// Two pictures of a page that moves are the same to the byte.
func TestPictureOfAPageThatMoves(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	s := gallery(t, map[string]string{"/": `<style>
		@keyframes turn { to { transform: translateX(300px) } } @keyframes come { from { opacity: 0 } to { opacity: 1 } }
		div { width: 100px; height: 100px; background: blue } #turns { animation: turn 1.3s infinite alternate }
		#comes { background: green; animation: come 60s both } #moves { background: red; transition: margin-left 60s }
		@media (prefers-reduced-motion: reduce) { #kind { background: green } }</style>
		<div id="turns"></div><div id="comes"></div><div id="moves"></div><div id="kind"></div><input autofocus>
		<script>onload = () => setTimeout(() => { moves.style.marginLeft = "400px" }, 50)</script>`})
	one, img := shot(t, b, s.URL, func(*scrape.Options) {})
	two, _ := shot(t, b, s.URL, func(o *scrape.Options) { o.Wait = 700 * time.Millisecond })
	if !bytes.Equal(one.PNG, two.PNG) {
		t.Error("two pictures differ")
	}
	if !is(img, 50, 50, blue) || !is(img, 50, 150, green) || !is(img, 450, 250, red) || !is(img, 50, 350, green) {
		t.Errorf("%v %v %v %v", img.At(50, 50), img.At(50, 150), img.At(450, 250), img.At(50, 350))
	}
}

func TestPictureOfAPart(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	s := gallery(t, map[string]string{"/": `<div style="height:2000px"></div>
		<div class="plan" style="width:100px;height:100px;background:blue"></div>
		<div class="ad" style="width:200px;height:100px;background:red;transition:opacity 60s">An ad</div>
		<div class="plan" style="width:150px;height:50px;background:green;font:16px/20px sans-serif">from <b>$</b><i>20</i> a month<div style="font-size:12px"><a>A. Writer</a><span style="margin-left:9px">2 hours ago</span></div></div>
		<div class="plan" style="display:none"></div>`})
	got, img := shot(t, b, s.URL, func(o *scrape.Options) { o.Include, o.Exclude = []string{".plan"}, []string{".ad"} })
	if img.Bounds() != image.Rect(0, 0, 200, 250) && img.Bounds() != image.Rect(0, 0, 150, 250) || !is(img, 50, 50, blue) || !is(img, 50, 150, white) || !is(img, 140, 240, green) {
		t.Errorf("%v, %v %v %v", img.Bounds(), img.At(50, 50), img.At(50, 150), img.At(140, 240))
	}
	var said []string
	for _, l := range got.Lines {
		said = append(said, l.Text)
		if l.X != 0 || l.Y < 195 || l.Y+l.Height > 250 || l.Width < 50 {
			t.Errorf("%+v", l)
		}
	}
	if strings.Join(said, "; ") != "from $20 a month; A. Writer 2 hours ago" {
		t.Errorf("it says %q", said)
	}

	o := scrape.Defaults()
	o.Formats, o.Include = []string{scrape.Screenshot}, []string{".sold"}
	if _, err := b.Show(t.Context(), view(t, s.URL, o)); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "include") {
		t.Errorf("a part that is not there: %v", err)
	}
}

// A page can put functions of its own in the place of the browser's, and is not asked by
// them.
func TestPictureOfAPageThatLies(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	s := gallery(t, map[string]string{"/": `<div class="plan" style="width:100px;height:100px;background:blue"></div><p style="margin:0;font:16px/20px sans-serif">$20 a month</p>
		<script>
			const none = () => { throw new Error("no") };
			for (const of of [Document, Element, ShadowRoot]) of.prototype.querySelectorAll = () => [];
			Element.prototype.getBoundingClientRect = Range.prototype.getBoundingClientRect = () => ({left: 0, top: 0, right: 1e300, bottom: NaN, width: -5, height: Infinity});
			for (const size of ["scrollWidth", "scrollHeight"]) Object.defineProperty(Element.prototype, size, {get: () => 1e9});
			Object.defineProperty(CharacterData.prototype, "data", {get: () => "x".repeat(1e8)});
			Object.defineProperty(document, "fonts", {get: none});
			Document.prototype.createTreeWalker = CSSStyleSheet.prototype.replaceSync = Array.prototype.map = Map.prototype.set = none;
			window.Promise = function () { none() };
			window.requestAnimationFrame = window.setTimeout = window.scrollTo = () => {};
			document.addEventListener("scroll", (e) => e.stopImmediatePropagation(), true);
		</script>`})
	got, img := shot(t, b, s.URL, whole)
	if img.Bounds() != image.Rect(0, 0, 800, 600) || !is(img, 50, 50, blue) || len(got.Lines) != 1 || got.Lines[0].Text != "$20 a month" || got.Lines[0].Y/10 != 10 || got.Warning != "" {
		t.Errorf("%v, %v, %d lines, %q", img.Bounds(), img.At(50, 50), len(got.Lines), got.Warning)
	}
	got, img = shot(t, b, s.URL, func(o *scrape.Options) { o.Include = []string{".plan"} })
	if img.Bounds() != image.Rect(0, 0, 100, 100) || len(got.Lines) != 0 {
		t.Errorf("a part of it: %v, %d lines", img.Bounds(), len(got.Lines))
	}
}
