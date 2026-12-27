package compare

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"image"
	"math/big"
	"slices"
	"strings"
	"unicode"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/number"
)

// Where what changed stands on a picture that was taken of the page later is in
// docs/design/screenshots.md, Beside a change of what a page says.

// Shown says where on a picture of a page what changed stands, or why there is no picture.
// Its JSON is the API's.
type Shown struct {
	Places []Place        `json:"places,omitzero"`
	Error  *failure.Error `json:"error,omitzero"`
}

// A Piece is a text that a picture shows, one of those of a page in their order.
type Piece struct {
	Text string
	On   bool // it goes on with the last word of the one before
	Place
}

const (
	// mostSame is in how many places a value may stand and still say where it was taken.
	mostSame = 3
	// oneThing is how far apart two places may be that are shown as one, in pixels.
	oneThing = 32
	// mostAround is how many times the places themselves one around them may be, or the line
	// around a column and what stands below it would be around all beside them too.
	mostAround = 4
	// mostJoins is how often places that have been joined are looked at for others near them.
	mostJoins = 8
	// beside is how far from its title a value of an entry is looked for, in words.
	beside = 100
	// neighbors are the lines looked at on either side for where one stood that is gone.
	neighbors = 3
	// widest is how far apart the lines around something gone may stand for its place to be
	// in the middle, where both are to be seen beside it, in pixels.
	widest = 100
	// shortest is how long the mark is where something is gone, in pixels.
	shortest = 120
)

// On gives the places in which a picture shows what changed, from the top of the page down,
// nil when it shows nothing of it. One where something is gone has no height. The picture is
// of another reading of the page than the result: what it does not say is not in it.
func (r *Result) On(pieces []Piece, picture image.Rectangle) []Place {
	if r.Difference == nil {
		return nil
	}
	s := see(pieces)
	places := s.lines(r.Held.Markdown, r.Edits)
	for _, f := range r.Difference.Fields {
		if stands := s.value(r.Held.Fields[f.Name], stretch{0, len(s.words)}); len(stands) <= mostSame {
			for _, at := range stands {
				places = append(places, s.places(at)...)
			}
		}
	}
	for _, e := range r.Difference.Entries {
		places = append(places, s.entry(e)...)
	}
	return joined(places, picture)
}

// A stretch is one of words.
type stretch struct{ from, to int }

// A sight is what a picture says, in words without the spaces between them.
type sight struct {
	table
	pieces []Piece
	words  []string
	keys   []int32
	of     []int      // the piece in which each begins
	taken  []bool     // the page's text has it too
	says   []*big.Rat // the number that each is, nil for none; read once, when one is looked for
}

func see(pieces []Piece) *sight {
	s := &sight{table: table{}, pieces: pieces}
	var text strings.Builder
	begins := make([]int, len(pieces))
	for i, p := range pieces {
		if !p.On {
			text.WriteByte(' ')
		}
		begins[i] = text.Len()
		text.WriteString(strings.Map(seen, p.Text))
	}
	at, of := 0, 0
	for _, w := range words(text.String()) {
		for of+1 < len(begins) && begins[of+1] <= at {
			of++
		}
		at += len(w)
		if strings.TrimSpace(w) != "" {
			s.words, s.keys, s.of = append(s.words, w), append(s.keys, s.number(w)), append(s.of, of)
		}
	}
	s.taken = make([]bool, len(s.words))
	return s
}

// read numbers the words of a text without the spaces between them.
func (s *sight) read(text string) (said []string, keys []int32) {
	for _, w := range words(strings.Map(seen, text)) {
		if strings.TrimSpace(w) != "" {
			said, keys = append(said, w), append(keys, s.number(w))
		}
	}
	return said, keys
}

// places are those of the pieces in which words begin.
func (s *sight) places(at stretch) (out []image.Rectangle) {
	for i := at.from; i < at.to; i++ {
		if i == at.from || s.of[i] != s.of[i-1] {
			out = append(out, s.pieces[s.of[i]].Rect())
		}
	}
	return out
}

// lines gives the places of the lines that came and went. The words of the page's text and
// those of the picture are put side by side, so that a line which stands there several times
// is found in its own place.
func (s *sight) lines(markdown string, edits []Edit) (out []image.Rectangle) {
	if len(edits) == 0 {
		return nil
	}
	var said []string
	var keys []int32
	var lines []stretch
	for l := range content.Lines(markdown) {
		if plain(l.Text) == "" {
			continue // which is none for comparing either
		}
		words, numbers := s.read(readable(l))
		lines = append(lines, stretch{len(said), len(said) + len(words)})
		said, keys = append(said, words...), append(keys, numbers...)
	}
	stands := s.beside(keys, lines)
	found := make([][]int, len(lines)) // where the words of each line stand, -1 for nowhere
	where := func(line int) []int {
		if line < 0 || line >= len(lines) {
			return nil
		}
		if found[line] == nil {
			found[line] = together(stands[lines[line].from:lines[line].to])
		}
		return found[line]
	}
	// ends are where the words of a line stand from the first to the last, for one of which half
	// are there. A page may have lost a hundred thousand lines beside one of as many words.
	type end struct {
		at           stretch
		known, there bool
	}
	ended := make([]end, len(lines))
	ends := func(line int) (stretch, bool) {
		if line < 0 || line >= len(lines) {
			return stretch{}, false
		}
		of := &ended[line]
		if !of.known {
			found, stands := 0, where(line)
			for _, n := range stands {
				if n < 0 {
					continue
				}
				if found++; found == 1 {
					of.at.from = n
				}
				of.at.to = n + 1
			}
			of.known, of.there = true, found > 0 && found*2 >= len(stands)
		}
		return of.at, of.there
	}
	came := map[int]bool{}
	for _, e := range edits {
		if e.Op == Added && e.at < len(lines) {
			came[e.at] = true
			of := lines[e.at]
			out = append(out, s.line(e, said[of.from:of.to], keys[of.from:of.to], where(e.at))...)
		}
	}
	for _, e := range edits {
		if e.Op == Removed && e.other == "" && !came[e.at] && !came[e.at-1] {
			out = append(out, s.gone(e, ends)...)
		}
	}
	return out
}

// readable is a line as a picture shows it: the number of a list's item is none of its text.
func readable(l content.Line) string {
	if l.Part == content.Alone && numbered.MatchString(strings.TrimLeft(l.Text, " \t")) {
		return numbered.ReplaceAllString(l.Seen, "")
	}
	return l.Seen
}

// beside finds for each word of the page's text the one of the picture that it is, -1 for
// none, and takes note of those that are one.
func (s *sight) beside(page []int32, lines []stretch) []int {
	begins := make([]bool, len(page)+1)
	for _, l := range lines {
		begins[l.from], begins[l.to] = true, true
	}
	hunks := diff(page, s.keys)
	settle(page, s.keys, hunks, begins)
	stands := make([]int, len(page))
	a, b := 0, 0
	same := func(to int) {
		for ; a < to; a, b = a+1, b+1 {
			stands[a], s.taken[b] = b, true
		}
	}
	for _, h := range hunks {
		same(h.a0)
		for ; a < h.a1; a++ {
			stands[a] = -1
		}
		b = h.b1
	}
	same(len(page))
	return stands
}

// settle moves what only the picture has to where it leaves the page's lines whole. Words
// that could stand before it and behind it go with the longer stretch: a title that the menu
// has too goes with what follows it, and the page's last line with what stands before it.
func settle(page, picture []int32, hunks []hunk, begins []bool) {
	for i := range hunks {
		h := &hunks[i]
		if h.a0 != h.a1 {
			continue
		}
		before, after := 0, len(page)
		if i > 0 {
			before = hunks[i-1].a1
		}
		if i+1 < len(hunks) {
			after = hunks[i+1].a0
		}
		most := 0
		for h.a0-most > before && page[h.a0-most-1] == picture[h.b1-most-1] {
			most++
		}
		up := after-h.a0 > h.a0-most-before
		by, best := 0, -1
		for n := range most + 1 {
			score := 0
			if begins[h.a0-n] {
				score = 2
			}
			if up && n == most || !up && n == 0 {
				score++
			}
			if score > best {
				by, best = n, score
			}
		}
		*h = hunk{h.a0 - by, h.a1 - by, h.b0 - by, h.b1 - by}
	}
}

// together are the places of a line's words without those that stand apart from the rest,
// which are others that say the same.
func together(stands []int) []int {
	var at []int
	for _, n := range stands {
		if n >= 0 {
			at = append(at, n)
		}
	}
	for len(at) > 1 && at[len(at)-1]-at[0] >= 2*len(at)+10 {
		if at[1]-at[0] > at[len(at)-1]-at[len(at)-2] {
			at = at[1:]
		} else {
			at = at[:len(at)-1]
		}
	}
	out := slices.Clone(stands)
	for i, n := range out {
		if len(at) == 0 || n < at[0] || n > at[len(at)-1] {
			out[i] = -1
		}
	}
	return out
}

// line gives the places of the words of a line that are new in it, or of all when none is,
// nil when the picture shows another one.
func (s *sight) line(e Edit, said []string, keys []int32, stands []int) (out []image.Rectangle) {
	isNew, gone := make([]bool, len(keys)), []int32(nil)
	if e.other != "" {
		other := oneOf(e.other)
		if e.Code {
			other = e.other
		}
		_, was := s.read(other)
		for _, h := range diff(was, keys) {
			gone = append(gone, was[h.a0:h.a1]...)
			for i := h.b0; i < h.b1; i++ {
				isNew[i] = true
			}
		}
	}
	whole := !slices.Contains(isNew, true)
	all, news, foundAll, foundNews := len(keys), 0, 0, 0
	first, last := -1, -1
	for i, at := range stands {
		counts := whole || isNew[i]
		if counts {
			news++
		}
		if at < 0 {
			if counts && figured(said[i]) {
				return nil
			}
			continue
		}
		if foundAll++; first < 0 {
			first = at
		}
		last = at
		if counts {
			foundNews++
			out = append(out, s.places(stretch{at, at + 1})...)
		}
	}
	if foundNews*4 < news*3 || foundAll*2 < all || foundAll == 0 {
		return nil
	}
	if whole && s.still(gone, stretch{first, last + 1}) {
		return nil
	}
	return out
}

// oneOf is a line of Markdown as a reader sees it.
func oneOf(text string) string {
	for l := range content.Lines(text) {
		return readable(l)
	}
	return ""
}

func figured(word string) bool { return strings.ContainsFunc(word, unicode.IsDigit) }

// still reports whether the picture shows words that the page has lost: most of them, in
// their order, within a stretch or right beside it, where the page's text has no words.
func (s *sight) still(gone []int32, at stretch) bool {
	if len(gone) == 0 {
		return false
	}
	near := len(gone)*5/4 + 2
	var rest []int32
	for i := max(at.from-near, 0); i < min(at.to+near, len(s.keys)); i++ {
		if !s.taken[i] {
			rest = append(rest, s.keys[i])
		}
	}
	left := len(gone)
	for _, h := range diff(gone, rest) {
		left -= h.a1 - h.a0
	}
	return left*4 >= len(gone)*3
}

// gone gives the place between the lines around one that went, or beside the nearer of them
// where they stand far apart, as around a film. It is nil when neither is there or the picture
// still shows the line. ends says where a line stands, and whether it does.
func (s *sight) gone(e Edit, ends func(line int) (stretch, bool)) []image.Rectangle {
	near := func(line, by int) (at stretch, away int) { // in lines, 0 for none
		for away = range neighbors {
			if at, there := ends(line + away*by); there {
				return at, away + 1
			}
		}
		return stretch{}, 0
	}
	text := oneOf(e.Text)
	if e.Code {
		text = e.Text
	}
	_, went := s.read(text)
	before, above := near(e.at-1, -1)
	after, below := near(e.at, 1)
	if len(went) == 0 || above > 0 && s.still(went, stretch{before.to, before.to}) || below > 0 && s.still(went, stretch{after.from, after.from}) {
		return nil
	}
	var last, next image.Rectangle
	if above > 0 {
		last = s.pieces[s.of[before.to-1]].Rect()
	}
	if below > 0 {
		next = s.pieces[s.of[after.from]].Rect()
	}
	var at image.Rectangle
	switch gap := next.Min.Y - last.Max.Y; {
	case above > 0 && below > 0 && gap >= 0 && gap <= widest:
		at = last.Union(next)
		at.Min.Y = last.Max.Y + gap/2
	case above > 0 && (below == 0 || above <= below): // the next line may stand in another column
		at = last
		at.Min.Y = last.Max.Y
	case below > 0:
		at = next
	default:
		return nil
	}
	at.Max.Y = at.Min.Y
	at.Max.X = max(at.Max.X, at.Min.X+shortest)
	return []image.Rectangle{at}
}

// value gives the stretches of words that say a value and touch some words. A page may have a
// million of them, and a list a thousand values to look for.
func (s *sight) value(v jsontext.Value, near stretch) (out []stretch) {
	switch v.Kind() {
	case '0':
		is, err := number.Of(v, true)
		if err != nil {
			return nil
		}
		if s.says == nil {
			s.says = make([]*big.Rat, len(s.words))
			for i, w := range s.words {
				if figured(w) {
					text, _ := json.Marshal(w)
					s.says[i], _ = number.Of(text, false)
				}
			}
		}
		for i := max(near.from-1, 0); i < min(near.to+1, len(s.says)); i++ {
			if n := s.says[i]; n != nil && n.Cmp(is) == 0 {
				out = append(out, stretch{i, i + 1})
			}
		}
	case '"':
		var text string
		if json.Unmarshal(v, &text) != nil {
			return nil
		}
		return s.text(text, near)
	}
	return out
}

// text gives the stretches of words that are a text and touch some words.
func (s *sight) text(text string, near stretch) (out []stretch) {
	_, keys := s.read(text)
	if len(keys) == 0 {
		return nil
	}
	for i := max(near.from-len(keys), 0); i <= min(near.to, len(s.keys)-len(keys)); i++ {
		if s.keys[i] == keys[0] && slices.Equal(s.keys[i:i+len(keys)], keys) {
			out = append(out, stretch{i, i + len(keys)})
			i += len(keys) - 1
		}
	}
	return out
}

// entry gives the places of an entry's title, and of one that is another those of its new
// values beside it.
func (s *sight) entry(e Entry) (out []image.Rectangle) {
	if e.HeldBack || e.Op == Gone {
		return nil
	}
	titles := s.text(e.name(), stretch{0, len(s.words)})
	if len(titles) > mostSame {
		return nil
	}
	for _, title := range titles {
		places := s.places(title)
		for name := range e.Before {
			nearest, far := stretch{}, beside+1
			for _, at := range s.value(e.Fields[name], stretch{title.from - beside, title.to + beside}) {
				if d := max(at.from-title.to, title.from-at.to, 0); d < far {
					nearest, far = at, d
				}
			}
			if far > beside {
				places = nil
				break
			}
			places = append(places, s.places(nearest)...)
		}
		out = append(out, places...)
	}
	return out
}

// joined puts places together that are one thing, from the top of the page down, as far as
// they lie within the picture. Where something is gone right beside what came, that is one
// place.
func joined(places []image.Rectangle, picture image.Rectangle) (out []Place) {
	type mark struct {
		image.Rectangle
		text int // how much of it are the places that are in it, in pixels
	}
	var marks []mark
	var seams []image.Rectangle
	for _, p := range places {
		if p.Dy() == 0 {
			p.Min.X, p.Max.X = max(p.Min.X, picture.Min.X), min(p.Max.X, picture.Max.X)
			if p.Min.X < p.Max.X && p.Min.Y >= picture.Min.Y && p.Min.Y <= picture.Max.Y {
				seams = append(seams, p)
			}
		} else if p = p.Intersect(picture); !p.Empty() {
			marks = append(marks, mark{p, p.Dx() * p.Dy()})
		}
	}
	near := func(a, b image.Rectangle) bool {
		return max(a.Min.X-b.Max.X, b.Min.X-a.Max.X) <= oneThing && max(a.Min.Y-b.Max.Y, b.Min.Y-a.Max.Y) <= oneThing
	}
	byPlace := func(a, b image.Rectangle) int {
		return cmp.Or(cmp.Compare(a.Min.Y, b.Min.Y), cmp.Compare(a.Min.X, b.Min.X))
	}
	sort := func() { slices.SortFunc(marks, func(a, b mark) int { return byPlace(a.Rectangle, b.Rectangle) }) }
	for grew, again := true, 0; grew && again < mostJoins; again++ {
		grew = false
		sort()
		var one []mark
		for _, p := range marks {
			// Those a place is near to are among the last.
			at := len(one) - 1
			for ; at >= 0; at-- {
				if !near(one[at].Rectangle, p.Rectangle) {
					continue
				}
				both := mark{one[at].Union(p.Rectangle), one[at].text + p.text}
				if both.Dx()*both.Dy() <= mostAround*both.text {
					one[at], grew = both, true
					break
				}
			}
			if at < 0 {
				one = append(one, p)
			}
		}
		marks = one
	}
	slices.SortFunc(seams, byPlace)
	for i, p := range seams {
		if !slices.ContainsFunc(marks, func(m mark) bool { return near(m.Rectangle, p) }) && (i == 0 || !near(seams[i-1], p)) {
			marks = append(marks, mark{Rectangle: p})
		}
	}
	sort()
	for _, p := range marks[:min(len(marks), mostAreas)] {
		out = append(out, placed(p.Rectangle))
	}
	return out
}
