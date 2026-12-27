package browser

import (
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
)

// What is a consent banner, and what is something else that lies over a page
// (docs/design/consent.md, How a banner is known).
func TestWhatAConsentBannerIs(t *testing.T) {
	t.Parallel()
	const asks = `<p>We use cookies.</p><a href="/privacy">More</a><button>OK</button>`
	banners := map[string]struct{ page, selector string }{
		"/platform": {`<div id="onetrust-consent-sdk"><div style="position:fixed;bottom:0">` + asks + `</div></div>`, "#onetrust-consent-sdk"},
		"/framed":   {`<div id="sp_message_container_12" style="position:fixed;inset:0"><iframe title="Message" src="OTHER/consent"></iframe></div>`, "#sp_message_container_12"},
		"/own":      {`<div class="bar cookie-bar wide" style="position:fixed;bottom:0">` + asks + `</div>`, "div.bar.cookie-bar"},
		"/sticky":   {`<section id="privacy:1" style="position:sticky;bottom:0">` + asks + `</section>`, `#privacy\:1`},
		"/around":   {`<div id="consent"><div><div class="b" style="position:fixed;top:0">` + asks + `</div></div></div>`, "div.b"},
		"/inside":   {`<div class="c" style="position:fixed;top:0"><form class="cookieForm"><input name="children" type="hidden"><input name="id" type="hidden">` + asks + `</form></div>`, "div.c"},
		"/links": {`<div id="cookie-notice" role="region" style="position:fixed;bottom:0">This site uses cookies. <a href="/cookies">Our policy</a>
			<a href="#accept">All</a> <a href="#refuse">Essential ones</a></div>`, "#cookie-notice"},
		"/services": {`<dialog open aria-labelledby="cookie-title"><h2 id="cookie-title">Cookies</h2>` + asks + strings.Repeat("<p>What one of our partners does with them.</p>", 300) + `</dialog>`, "dialog"},
		"/german":   {`<div id="dsgvo" style="position:fixed;top:0">Wir verwenden Cookies.<div role="button">Alle akzeptieren</div><a href="/datenschutz">Mehr</a></div>`, "#dsgvo"},
		"/japanese": {`<div id="consent" style="position:fixed;top:0">クッキーを使用しています。<button>同意する</button></div>`, "#consent"},
		"/component": {`<own-consent></own-consent><script>
			customElements.define("own-consent", class extends HTMLElement { connectedCallback() {
				this.attachShadow({mode: "open"}).innerHTML = '<style>div { position: fixed; top: 0 }</style><div>` + asks + `</div>';
			}});</script>`, "own-consent"},
		"/shadowed": {`<div id="at"><i></i><div style="position:fixed;top:0"></div></div><script>
			document.querySelector("#at div").attachShadow({mode: "open"}).innerHTML = '<div id="consent-layer">` + asks + `</div>'</script>`, "#consent-layer"},
		"/nameless": {`<div class="page"><div style="position:fixed;top:0"><section aria-label="Cookies">` + asks + `</section></div><p>More of the page.</p></div>`, "div"},
		"/button":   {`<div class="layer show" style="position:fixed;inset:0">We use cookies. <a href="/privacy">More</a><button id="AcceptCookies">All</button></div>`, "div.layer.show"},
		"/modal":    {`<dialog class="cookies">` + asks + `</dialog><script>document.querySelector("dialog").showModal()</script>`, "dialog.cookies"},
		"/unseen":   {`<div id="cookies" style="position:fixed;display:none">` + asks + `</div>`, ""},
	}
	others := map[string]string{
		"/article":    `<main id="cookies"><h1>What cookies are</h1>` + asks + `</main>`,
		"/flows":      `<div class="cookie-banner">` + asks + `</div>`,
		"/shop":       `<header id="cookie-shop" style="position:sticky;top:0"><nav><a href="/">Our cookies</a> <a href="/policy">Delivery</a></nav><button>Cart</button></header>`,
		"/offer":      `<div class="newsletter" style="position:fixed;bottom:0">A tenth off your first cookies! <a href="/privacy">Privacy</a><button>I agree</button></div>`,
		"/login":      `<div id="privacy-wall" style="position:fixed;inset:0">Log in. We use cookies. <a href="/privacy">Privacy</a><input type="password"><button>Log in</button></div>`,
		"/age":        `<div id="consent" style="position:fixed;inset:0">Are you over 18? <button>Accept</button><button>Leave</button></div>`,
		"/terms":      `<div id="privacy-notice" style="position:fixed;top:0">Our privacy statement has changed. <button>Dismiss</button></div>`,
		"/contents":   `<div class="cookies-guide" style="position:sticky;top:0"><div role="navigation">Setting cookies, Privacy</div><button>Fold</button></div>`,
		"/toc":        `<div class="cookies-toc" style="position:sticky;top:0"><a href="#what">What cookies are</a> <a href="#policy">A policy for them</a></div>`,
		"/unnamed":    `<div class="fixed bottom-0" style="position:fixed;bottom:0">` + asks + `</div>`,
		"/settings":   `<footer class="legal" style="position:sticky;bottom:0">How we use cookies: <a href="/privacy">Privacy</a> <button id="cookie-settings">Settings</button></footer>`,
		"/bargain":    `<div class="offer" style="position:fixed;bottom:0">Cookies for a tenth less! <a href="/policy">Delivery</a><button id="accept-offer">Take it</button></div>`,
		"/unanswered": `<div class="cookie-count" style="position:fixed;bottom:0">Your basket has 3 cookies.</div>`,
	}
	all := map[string]string{}
	for path, b := range banners {
		all[path] = "<p>The text of the page.</p>" + b.page
	}
	for path, page := range others {
		all[path] = "<p>The text of the page.</p>" + page
	}
	b, at := local(t, &address.Guard{Private: true}), served(t, all)
	show := func(path string, with func(*scrape.Options)) *scrape.Rendering {
		t.Helper()
		o := scrape.Defaults()
		with(&o)
		got, err := b.Show(t.Context(), view(t, at+path, o))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return got
	}
	as := func(*scrape.Options) {}
	marked := func(r *scrape.Rendering) bool { return strings.Contains(string(r.Body), content.ConsentMark) }

	for path, want := range banners {
		got := show(path, as)
		if got.Banner != want.selector || !marked(got) && path != "/component" {
			t.Errorf("%s: the banner is %q and should be %q; marked: %t", path, got.Banner, want.selector, marked(got))
		}
	}
	for path := range others {
		if got := show(path, as); got.Banner != "" || marked(got) {
			t.Errorf("%s: %q is taken for a banner; marked: %t", path, got.Banner, marked(got))
		}
	}
	if got := show("/platform", func(o *scrape.Options) { o.Banners = true }); got.Banner != "" || marked(got) {
		t.Errorf("a banner that belongs to the page: %q is left out", got.Banner)
	}
	if got := show("/own", func(o *scrape.Options) { o.Include = []string{".cookie-bar p:contains('use')", "div.wide a"} }); got.Banner != "" || marked(got) {
		t.Errorf("a banner that is asked for: %q is left out", got.Banner)
	}
	if got := show("/own", func(o *scrape.Options) { o.Include = []string{"p"} }); got.Banner == "" {
		t.Error("a banner beside what is asked for is there")
	}
}

func TestActionsOnAPageWithAConsentBanner(t *testing.T) {
	t.Parallel()
	const page = `<body style="margin:0"><button id="tab">Tab</button><input id="q"><p id="out">first</p><div style="height:3000px"></div>`
	const asks = `<p>We use cookies.</p><a href="/privacy">More</a><button id="yes">Accept</button>`
	const script = `<script>
		tab.onclick = () => out.textContent = "second";
		q.oninput = () => out.textContent = q.value;
		yes.onclick = () => { out.textContent = "accepted"; yes.closest(".consent").remove(); };
		addEventListener("scroll", () => out.textContent = "at " + scrollY);</script>`
	b := local(t, &address.Guard{Private: true})
	at := served(t, map[string]string{
		"/over":  page + `<div class="consent" style="position:fixed;inset:0;background:#fff">` + asks + `</div>` + script,
		"/modal": page + `<dialog class="consent" onclose="out.textContent = 'closed'">` + asks + `</dialog><script>document.querySelector("dialog").showModal()</script>` + script,
		"/shut":  `<html style="overflow:hidden">` + page + `<div class="consent" style="position:fixed;bottom:0">` + asks + `</div>` + script,
	})
	for _, test := range []struct{ path, actions, want string }{
		{"/over", `{"click": "#tab"}`, "second"},
		{"/over", `{"click": "#yes"}`, "accepted"},
		{"/over", `{"click": "#yes"}, {"click": "#tab"}`, "second"},
		{"/modal", `{"click": "#tab"}`, "second"},
		{"/modal", `{"fill": "#q", "with": "lamp"}`, "lamp"},
		{"/modal", `{"click": "#yes"}`, "accepted"},
		{"/shut", `{"scroll": 1}`, "at 800"},
	} {
		got, err := acted(t, b, at+test.path, test.actions)
		if err != nil {
			t.Errorf("%s, %s: %v", test.path, test.actions, err)
			continue
		}
		if !strings.Contains(string(got.Body), `<p id="out">`+test.want+`</p>`) {
			t.Errorf("%s, %s: the page does not say %q: %s", test.path, test.actions, test.want, got.Body)
		}
	}

	o := scrape.Defaults()
	o.Banners, o.Actions = true, []scrape.Action{{Click: "#tab"}}
	if _, err := b.Show(t.Context(), view(t, at+"/over", o)); !failure.Is(err, failure.Action) || !strings.Contains(err.Error(), "covered by") {
		t.Errorf("below a banner that belongs to the page: %v", err)
	}
}

// A banner is left out and not answered: nothing in it is pressed, sent or closed, so that no
// link in it is followed either, wherever it leads.
func TestAConsentBannerIsNotAnswered(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	at := served(t, map[string]string{"/": `<p>The text of the page.</p><p id="heard"></p>
		<dialog id="cookies"><form method="dialog"><p>We use cookies.</p><a href="/privacy">More</a><button autofocus>Accept</button><button>Refuse</button></form></dialog>
		<script>
			for (const kind of ["mousedown", "click", "keydown", "submit", "cancel", "close", "change"]) addEventListener(kind, () => heard.append(kind + " "), true);
			cookies.showModal();
		</script>`})
	o := scrape.Defaults()
	o.Formats = []string{scrape.Markdown, scrape.Screenshot}
	got, err := b.Show(t.Context(), view(t, at+"/", o))
	if err != nil {
		t.Fatal(err)
	}
	if got.Banner != "#cookies" || got.URL != at+"/" || !strings.Contains(string(got.Body), `<p id="heard"></p>`) {
		t.Errorf("the banner is %q, the page %s:\n%s", got.Banner, got.URL, got.Body)
	}
}

// Beside a banner, what is only empty for now stays in the page.
func TestWhatIsNoShadeOfAConsentBanner(t *testing.T) {
	t.Parallel()
	b := local(t, &address.Guard{Private: true})
	at := served(t, map[string]string{"/": `<p>The text of the page.</p><div id="didomi-host"><p>We use cookies.</p></div>
		<div id="shut" style="position:fixed;inset:0;background:rgba(0,0,0,.5);opacity:0"></div>
		<div id="gone" style="position:fixed;inset:0;background:rgba(0,0,0,.5);visibility:hidden"></div>
		<div id="login" style="position:fixed;inset:0;background:rgba(0,0,0,.5)"><p>Log in</p></div>
		<div id="shade" style="position:fixed;inset:0;background:rgba(0,0,0,.5)"></div>`})
	got, err := b.Show(t.Context(), view(t, at+"/", scrape.Defaults()))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"didomi-host": true, "shade": true, "shut": false, "gone": false, "login": false} {
		_, rest, found := strings.Cut(string(got.Body), `id="`+id+`"`)
		tag, _, _ := strings.Cut(rest, ">")
		if !found || strings.Contains(tag, content.ConsentMark) != want {
			t.Errorf("%s: %q; it should be left out: %t", id, tag, want)
		}
	}
}
