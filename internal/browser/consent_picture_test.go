//go:build !race

package browser

import (
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/scrape"
)

func TestAPictureWithoutTheConsentBanner(t *testing.T) {
	t.Parallel()
	const page = `<div style="height:1500px;background:blue"></div>`
	const asks = `<div id="cookies" style="position:fixed;left:0;right:0;bottom:0;height:300px;background:red">We use cookies. <a href="/privacy">More</a> <button>OK</button></div>`
	const shade = `<div class="wall" style="position:fixed;inset:0;background:rgba(0,0,0,.5)"></div>`
	b := local(t, &address.Guard{Private: true})
	s := gallery(t, map[string]string{
		"/over":   page + shade + asks,
		"/within": page + `<div style="position:fixed;inset:0;background:rgba(0,0,0,.5)"><div><div id="cmpwrapper"><p>We use cookies.</p></div></div></div>`,
		"/fixed":  `<style>body{position:fixed;width:100%;overflow-y:scroll}</style>` + page + asks,
		"/shut":   `<style>html,body{overflow:hidden;height:100%}</style>` + page + asks,
		"/late": page + `<script>addEventListener("scroll", () => setTimeout(() =>
			document.body.insertAdjacentHTML("beforeend", '<div id="didomi-host"><div style="position:fixed;inset:0;background:red">We use cookies.</div></div>'), 50), {once: true})</script>`,
		"/none": `<div style="position:fixed;inset:0;background:rgba(0,0,0,.5)"></div>` + page,
	})
	for _, path := range []string{"/over", "/within", "/fixed", "/shut", "/late"} {
		_, img := shot(t, b, s.URL+path, whole)
		if r := img.Bounds(); r.Dy() != 1500 {
			t.Errorf("%s: the picture is %d high and should be 1500", path, r.Dy())
			continue
		}
		for _, y := range []int{10, 400, 590, 1400} {
			if !is(img, 400, y, blue) {
				t.Errorf("%s: at %d the picture is %v", path, y, img.At(400, y))
			}
		}
	}
	if _, img := shot(t, b, s.URL+"/none", func(*scrape.Options) {}); is(img, 400, 10, blue) {
		t.Error("a shade that no banner stands on is left out")
	}
	if _, img := shot(t, b, s.URL+"/over", func(o *scrape.Options) { o.Banners = true }); !is(img, 700, 590, red) {
		t.Errorf("a banner that belongs to the page is not in the picture: %v", img.At(700, 590))
	}
	if _, img := shot(t, b, s.URL+"/over", func(o *scrape.Options) { o.Include = []string{"#cookies"} }); !is(img, 700, 290, red) {
		t.Errorf("a banner that is asked for is not in the picture: %v", img.At(700, 290))
	}
}
