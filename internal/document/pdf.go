package document

import (
	"context"
	"errors"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/klippa-app/go-pdfium"
	pdferrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
)

const (
	pdfsAtOnce = 2
	pdfMemory  = 256 << 20 // for one document, in bytes
	pdfPages   = 5000      // of one document
	pdfLetters = 500_000   // of one page, which take 200 bytes each and more
)

// An engine is PDFium, loaded for the first PDF.
type engine struct {
	mu    sync.Mutex
	pool  pdfium.Pool
	stop  context.CancelFunc
	turns chan struct{} // holds one for each document that is being read
	next  *room         // for the instance being made
}

func (e *engine) load() (pdfium.Pool, chan struct{}, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pool != nil {
		return e.pool, e.turns, nil
	}
	ctx, stop := context.WithCancel(context.Background())
	memory := experimental.MemoryAllocatorFunc(func(_, _ uint64) experimental.LinearMemory { return e.next })
	pool, err := webassembly.Init(webassembly.Config{
		Context:  experimental.WithMemoryAllocator(experimental.WithCompilationWorkers(ctx, runtime.GOMAXPROCS(0)), memory),
		MaxTotal: pdfsAtOnce,
		// What a document could make PDFium do stays in its memory: it has no files.
		FSConfig: wazero.NewFSConfig(),
		Stdout:   io.Discard,
		Stderr:   io.Discard,
		RuntimeConfig: wazero.NewRuntimeConfig().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithCloseOnContextDone(true),
	})
	if err != nil {
		stop()
		return nil, nil, err
	}
	// Compiling PDFium leaves hundreds of megabytes behind, which would stand beside
	// what the first documents take.
	debug.FreeOSMemory()
	e.pool, e.stop, e.turns = pool, stop, make(chan struct{}, pdfsAtOnce)
	return e.pool, e.turns, nil
}

// instance is a new instance of PDFium, whose memory is the room. The pool makes it here
// and now, as whoever asks for one has a turn.
func (e *engine) instance(ctx context.Context, pool pdfium.Pool, memory *room) (pdfium.Pdfium, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.next = memory
	return pool.GetInstanceWithContext(ctx)
}

// close ends the documents that are being read, and then PDFium: its memory is in use
// until they have ended.
func (e *engine) close() {
	e.mu.Lock()
	pool, stop, turns := e.pool, e.stop, e.turns
	e.pool = nil
	e.mu.Unlock()
	if pool == nil {
		return
	}
	stop()
	for range pdfsAtOnce {
		turns <- struct{}{}
	}
	pool.Close()
}

// read turns a PDF into a page, up to as many of its pages as most says unless that is 0.
func (e *engine) read(ctx context.Context, body []byte, most int, p *page) error {
	pool, turns, err := e.load()
	if err != nil {
		return err
	}
	select {
	case turns <- struct{}{}:
		defer func() { <-turns }()
	case <-ctx.Done():
		return ctx.Err()
	}
	memory, err := newRoom(pdfMemory)
	if err != nil {
		return err
	}
	defer memory.release()
	f, err := e.instance(ctx, pool, memory)
	if err != nil {
		return err
	}
	// The instance ends with the page's time, whatever the document has it do.
	ended, watched, killed := make(chan struct{}), make(chan struct{}), false
	go func() {
		defer close(watched)
		select {
		case <-ctx.Done():
			killed = true
			f.Kill()
		case <-ended:
		}
	}()
	defer func() {
		close(ended)
		if <-watched; !killed {
			f.Close()
		}
	}()
	err = readPDF(ctx, f, body, most, p)
	if memory.short {
		// PDFium has ended, or gone on without what it had no room for.
		return failure.New(failure.TooLarge, "the PDF document needs more than %d MB of memory to be read", pdfMemory>>20)
	}
	return err
}

func readPDF(ctx context.Context, f pdfium.Pdfium, body []byte, most int, p *page) error {
	doc, err := f.OpenDocument(&requests.OpenDocument{File: &body})
	if errors.Is(err, pdferrors.ErrPassword) || errors.Is(err, pdferrors.ErrSecurity) {
		return protected(PDF)
	}
	if err != nil {
		return err
	}
	count, err := f.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return err
	}
	last := count.PageCount
	if most > 0 {
		last = min(last, most)
	}
	if last > pdfPages {
		return failure.New(failure.TooLarge, "the PDF document has %d pages, more than %d", last, pdfPages)
	}
	if title, err := f.FPDF_GetMetaText(&requests.FPDF_GetMetaText{Document: doc.Document, Tag: "Title"}); err == nil {
		p.title = title.Value
	}
	var pages [][]piece
	said, pieces := content.NewBudget(ctx, content.MaxHTML), 0
	for i := range last {
		loaded, err := f.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc.Document, Index: i})
		if err != nil {
			return err
		}
		at := requests.Page{ByReference: &loaded.Page}
		if err := countLetters(f, at, i+1); err != nil {
			return err
		}
		text, err := f.GetPageTextStructured(&requests.GetPageTextStructured{Page: at, Mode: requests.GetPageTextStructuredModeRects, CollectFontInformation: true})
		if err != nil {
			return err
		}
		letters, err := f.GetPageTextStructured(&requests.GetPageTextStructured{Page: at, Mode: requests.GetPageTextStructuredModeChars})
		if err != nil {
			return err
		}
		var lines []piece
		for _, r := range text.Rects {
			lines = append(lines, pieceOf(boxOf(r.PointPosition), r.FontInformation))
			said.Take(len(r.Text))
		}
		if len(letters.Chars) == 0 {
			if shown, err := f.FPDFPage_CountObjects(&requests.FPDFPage_CountObjects{Page: at}); err == nil && shown.Count > 0 {
				p.pictures = append(p.pictures, i+1)
			}
		}
		page := apart(ctx, lines, letters.Chars, pdfLinks(f, doc.Document, loaded.Page, said))
		pages, pieces = append(pages, page), pieces+len(page)
		if _, err := f.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: loaded.Page}); err != nil {
			return err
		}
		if !said.Goes() {
			return said.Err()
		}
		if pieces > content.MaxNodes {
			return tooLarge("has more than %d pieces of text", content.MaxNodes)
		}
	}
	write(pages, p)
	p.pages = last
	return nil
}

func boxOf(at responses.CharPosition) box { return box{at.Left, at.Top, at.Right, at.Bottom} }

// countLetters refuses a page of too many letters before each is asked for.
func countLetters(f pdfium.Pdfium, page requests.Page, number int) error {
	text, err := f.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page})
	if err != nil {
		return err
	}
	count, err := f.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: text.TextPage})
	if err != nil {
		return err
	}
	if count.Count > pdfLetters {
		return tooLarge("has more than %d letters on page %d", pdfLetters, number)
	}
	_, err = f.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: text.TextPage})
	return err
}

// pdfLinks are where a page links to addresses of the web, as long as there is a budget:
// a document names an address once for as many links as it likes.
func pdfLinks(f pdfium.Pdfium, doc references.FPDF_DOCUMENT, page references.FPDF_PAGE, b *content.Budget) []pdfLink {
	var out []pdfLink
	next := 0
	for range 10_000 {
		found, err := f.FPDFLink_Enumerate(&requests.FPDFLink_Enumerate{Page: requests.Page{ByReference: &page}, StartPos: next})
		if err != nil || found.Link == nil || found.NextStartPos == nil {
			break
		}
		next = *found.NextStartPos
		action, err := f.FPDFLink_GetAction(&requests.FPDFLink_GetAction{Link: *found.Link})
		if err != nil || action.Action == nil {
			continue
		}
		to, err := f.FPDFAction_GetURIPath(&requests.FPDFAction_GetURIPath{Document: doc, Action: *action.Action})
		if err != nil || to.URIPath == nil || !strings.HasPrefix(*to.URIPath, "http://") && !strings.HasPrefix(*to.URIPath, "https://") {
			continue
		}
		if !b.Take(len(*to.URIPath)) {
			break
		}
		at, err := f.FPDFLink_GetAnnotRect(&requests.FPDFLink_GetAnnotRect{Link: *found.Link})
		if err != nil || at.Rect == nil {
			continue
		}
		out = append(out, pdfLink{box{float64(at.Rect.Left), float64(at.Rect.Top), float64(at.Rect.Right), float64(at.Rect.Bottom)}, *to.URIPath})
	}
	return out
}
