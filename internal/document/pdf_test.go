package document

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// pdfOf writes a PDF of the pages' content streams, whose fonts are /R for regular, /B
// for bold and /C for code. more goes into the document's trailer, and a page's links
// into it.
func pdfOf(more string, links string, pages ...string) []byte {
	var b bytes.Buffer
	var at []int
	object := func(text string) {
		at = append(at, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(at), text)
	}
	b.WriteString("%PDF-1.7\n")
	object("<</Type/Catalog/Pages 2 0 R>>")
	var kids strings.Builder
	for i := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 4+2*i)
	}
	object(fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", len(pages), kids.String()))
	font := func(name string) string {
		return "<</Type/Font/Subtype/Type1/Encoding/WinAnsiEncoding/BaseFont/" + name + ">>"
	}
	object("<</Font<</R " + font("Helvetica") + "/B " + font("Helvetica-Bold") + "/C " + font("Courier") + ">>>>")
	for i, text := range pages {
		object(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Resources 3 0 R/Contents %d 0 R/Annots[%s]>>", 5+2*i, links))
		object(fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", len(text), text))
	}
	object("<</Title(The title)>>")
	start := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, n := range at {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R/Info %d 0 R%s>>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, len(at), more, start)
	return b.Bytes()
}

// say sets text on a page: in a font of a size, from a place on.
func say(font string, size, x, y float64, text string) string {
	return fmt.Sprintf("BT /%s %g Tf %g %g Td (%s) Tj ET\n", font, size, x, y, text)
}

func TestPDF(t *testing.T) {
	first := say("R", 9, 72, 760, "Annual report, 2026") +
		say("B", 24, 72, 700, "A report") +
		say("B", 16, 72, 660, "1. Results") +
		say("R", 11, 72, 640, "The first paragraph is of three lines, the second of which ends in a di-") +
		say("R", 11, 72, 626, "vided word. It says ") + say("B", 11, 171, 626, "this") + say("R", 11, 195, 626, "and links to a page of a state-of-") +
		"BT /R 11 Tf 72 612 Td (the-art site \\(or 10) Tj /R 7 Tf 4 Ts (6) Tj /R 11 Tf 0 Ts ( of them\\).) Tj ET\n" +
		say("R", 11, 72, 584, "\x95 One point that runs on over the end of the line it begins in, as long") +
		say("R", 11, 82, 570, "points do") +
		say("R", 11, 72, 556, "\x95 Another") +
		say("B", 11, 72, 528, "Prices") +
		say("B", 11, 72, 510, "Plan") + say("B", 11, 200, 510, "Price") + say("B", 11, 300, 510, "Seats") +
		say("R", 11, 72, 494, "Free") + say("R", 11, 200, 494, "$0") + say("R", 11, 300, 494, "1") +
		say("R", 11, 72, 478, "Pro") + say("R", 11, 200, 478, "$20") + say("R", 11, 300, 478, "10") +
		say("C", 11, 72, 440, "webb scrape") + say("C", 11, 72, 426, "webb crawl") +
		say("R", 11, 72, 390, "A sentence that is not at its end when the page is, since it goes on") +
		say("R", 9, 300, 30, "Page 1 of 3")
	second := say("R", 9, 72, 760, "Annual report, 2026") +
		say("R", 11, 72, 700, "on the next page.") +
		say("R", 9, 300, 30, "Page 2 of 3")
	third := say("R", 9, 72, 760, "Annual report, 2026") + say("R", 11, 72, 700, "The end.") + say("R", 9, 300, 30, "Page 3 of 3")
	link := "<</Type/Annot/Subtype/Link/Rect[194 622 250 636]/A<</S/URI/URI(https://example.com/?a=1&b=2)>>>>"
	title, got := readAll(t, pdfOf("", link, first, second, third), "")
	same(t, title, "The title")
	same(t, got, `<h1>A report</h1>
<h2>1. Results</h2>
<p>The first paragraph is of three lines, the second of which ends in a divided word. It says <strong>this</strong> <a href="https://example.com/?a=1&amp;b=2">and links to</a> a page of a state-of-the-art site (or 10⁶ of them).</p>
<ul><li>One point that runs on over the end of the line it begins in, as long points do</li>
<li>Another</li>
</ul>
<h3>Prices</h3>
<table><tr><th>Plan</th><th>Price</th><th>Seats</th></tr>
<tr><td>Free</td><td>$0</td><td>1</td></tr>
<tr><td>Pro</td><td>$20</td><td>10</td></tr>
</table>
<pre><code>webb scrape
webb crawl</code></pre>
<p>A sentence that is not at its end when the page is, since it goes on on the next page.</p>
<p>The end.</p>
`)
}

func TestPagesWithoutText(t *testing.T) {
	p, err := reader.Read(t.Context(), pdfOf("", "", say("R", 11, 72, 700, "text"), "72 700 m 200 700 l S\n", ""), PDF, Options{})
	if err != nil {
		t.Fatal(err)
	}
	// The second shows a line, the third nothing.
	if p.Pages != 3 || !slices.Equal(p.Pictures, []int{2}) {
		t.Errorf("got %d pages, of which %v are pictures", p.Pages, p.Pictures)
	}
}

func TestSomePagesOfAPDF(t *testing.T) {
	long := pdfOf("", "", append([]string{say("R", 11, 72, 700, "One."), say("R", 11, 72, 700, "Two."), say("R", 11, 72, 700, "Three."), "72 700 m 200 700 l S\n"}, make([]string, pdfPages)...)...)
	for text, want := range map[string]string{"1-2": "One.2Two.", "2": "2Two.", "2-3": "2Two.3Three.", "3-": "", "4": "", "5-6": ""} {
		pages, err := PagesOf(text)
		if err != nil {
			t.Fatal(err)
		}
		p, err := reader.Read(t.Context(), long, PDF, Options{Pages: pages, Marks: true})
		if text == "3-" {
			if !failure.Is(err, failure.TooLarge) || !strings.Contains(err.Error(), "has 5004 pages, and more than 5000 are not read at a time") {
				t.Errorf("%s: %v", text, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		_, got, _ := strings.Cut(string(p.HTML), "<body>\n")
		got = strings.NewReplacer("<p>", "", "</p>\n", "", `<span role="doc-pagebreak" aria-label="`, "", `"></span>`, "", "</body></html>\n", "").Replace(got)
		if p.Pages != 5004 || got != want || (text == "4") != slices.Equal(p.Pictures, []int{4}) {
			t.Errorf("%s: got %q of %d pages, pictures %v", text, got, p.Pages, p.Pictures)
		}
	}
	if _, err := reader.Read(t.Context(), pdfOf("", "", "", ""), PDF, Options{Pages: Pages{First: 3}}); !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "has 2 pages, and no page 3") {
		t.Errorf("got %v", err)
	}
}

func TestPagesOf(t *testing.T) {
	for text, want := range map[string]Pages{"": {}, "12": {12, 12}, "3-12": {3, 12}, "300-": {300, 0}, "7-7": {7, 7}} {
		if got, err := PagesOf(text); err != nil || got != want {
			t.Errorf("%q: got %v, %v", text, got, err)
		}
	}
	for _, text := range []string{"0", "-3", "3-2", "all", "1,3", "1 - 3", "9999999999", "0-3"} {
		if got, err := PagesOf(text); err == nil {
			t.Errorf("%q: got %v", text, got)
		}
	}
}

func TestPDFsThatCannotBeRead(t *testing.T) {
	locked := pdfOf("/ID[<00><00>]/Encrypt<</Filter/Standard/V 1/R 2/P -4/O<"+strings.Repeat("00", 32)+">/U<"+strings.Repeat("00", 32)+">>>", "", say("R", 11, 72, 700, "secret"))
	fails(t, locked, "", failure.Refused, "the PDF document is protected by a password")
	fails(t, pdfOf("", "", make([]string, pdfPages+1)...), "", failure.TooLarge, "has 5001 pages, and more than 5000 are not")
}

func TestAPDFEndsWithItsTime(t *testing.T) {
	small := pdfOf("", "", say("R", 11, 72, 700, "small"))
	if _, err := reader.Read(t.Context(), small, PDF, Options{}); err != nil {
		t.Fatal(err)
	}
	long := pdfOf("", "", strings.Repeat(say("R", 11, 72, 700, "long"), 400_000))
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	ended := make(chan error, 1)
	go func() {
		_, err := reader.Read(ctx, long, PDF, Options{})
		ended <- err
	}()
	select {
	case err := <-ended:
		if f := failure.Of(err); f == nil || f.Code != failure.Timeout {
			t.Errorf("got %v, want a timeout", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading went on after its time")
	}
	// The next is read as if nothing had been.
	if _, err := reader.Read(t.Context(), small, PDF, Options{}); err != nil {
		t.Error(err)
	}
}

// PDFium asks for its memory once, and not while its instance is told to end.
func TestARoomIsGivenWhole(t *testing.T) {
	r, err := newRoom(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer r.release()
	if got := len(r.Reallocate(1 << 16)); got != 1<<20 || r.short {
		t.Errorf("%d bytes, short: %v", got, r.short)
	}
	if got := r.Reallocate(1<<20 + 1); got != nil || !r.short {
		t.Errorf("more than there is: %d bytes, short: %v", len(got), r.short)
	}
}

func TestClosingWhileAPDFIsRead(t *testing.T) {
	var r Reader
	if _, err := r.Read(t.Context(), pdfOf("", "", say("R", 11, 72, 700, "small")), PDF, Options{}); err != nil {
		t.Fatal(err)
	}
	long := pdfOf("", "", strings.Repeat(say("R", 11, 72, 700, "long"), 400_000))
	ended := make(chan error, 1)
	go func() {
		_, err := r.Read(t.Context(), long, PDF, Options{})
		ended <- err
	}()
	for len(r.pdf.turns) == 0 {
		time.Sleep(time.Millisecond)
	}
	r.Close()
	select {
	case err := <-ended:
		if err == nil {
			t.Error("the document was read to its end")
		}
	case <-time.After(5 * time.Second):
		t.Error("the document was still being read after Close")
	}
}

func TestCloseEndsThoseWaitingForATurn(t *testing.T) {
	var r Reader
	if _, err := r.Read(t.Context(), pdfOf("", "", say("R", 11, 72, 700, "small")), PDF, Options{}); err != nil {
		t.Fatal(err)
	}
	long := pdfOf("", "", strings.Repeat(say("R", 11, 72, 700, "long"), 400_000))
	ended := make(chan error, pdfsAtOnce+2)
	for range pdfsAtOnce + 2 {
		go func() {
			_, err := r.Read(t.Context(), long, PDF, Options{})
			ended <- err
		}()
	}
	for len(r.pdf.turns) < pdfsAtOnce {
		time.Sleep(time.Millisecond)
	}
	r.Close()
	limit := time.After(5 * time.Second)
	for i := range pdfsAtOnce + 2 {
		select {
		case err := <-ended:
			if err == nil {
				t.Error("a document was read after Close")
			}
		case <-limit:
			t.Fatalf("%d of %d documents were still being read after Close", pdfsAtOnce+2-i, pdfsAtOnce+2)
		}
	}
	if len(r.pdf.turns) != 0 {
		t.Error("whoever asks for a turn now waits for one that does not come")
	}
	if _, err := r.Read(t.Context(), long, PDF, Options{}); err == nil {
		t.Error("PDFium was loaded again after Close")
	}
}

func TestPDFsAtOnce(t *testing.T) {
	var wait sync.WaitGroup
	for i := range 3 * pdfsAtOnce {
		wait.Go(func() {
			said := fmt.Sprintf("document %d", i)
			p, err := reader.Read(t.Context(), pdfOf("", "", say("R", 11, 72, 700, said)), PDF, Options{})
			if err != nil || !strings.Contains(string(p.HTML), "<p>"+said+"</p>") || p.Pages != 1 {
				t.Errorf("%s: %v, %v", said, p, err)
			}
		})
	}
	wait.Wait()
}
