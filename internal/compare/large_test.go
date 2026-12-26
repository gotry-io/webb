package compare

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// Large pages in the forms that are hardest to compare. The largest that are read hold
// 10 MB.
func TestLargePages(t *testing.T) {
	size := (5 << 20) / slower
	r := rand.New(rand.NewPCG(9, 10))
	fill := func(line func(i int) string) string {
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			b.WriteString(line(i))
		}
		return b.String()
	}
	sentence := func(i int) string { return fmt.Sprintf("- Entry %d costs $%d a month\n", i, i%90) }
	entries := fill(sentence)
	shuffled := strings.SplitAfter(entries, "\n")
	r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	random := func() string {
		return fill(func(int) string { return fmt.Sprintf("%c%c\n", 'a'+r.IntN(26), 'a'+r.IntN(26)) })
	}
	blob := fill(func(i int) string { return fmt.Sprintf("word%d ", r.IntN(1000)) })
	clock := func(hours int) string {
		return fill(func(i int) string { return fmt.Sprintf("Entry %d was posted %d hours ago\n", i, hours) })
	}
	below := func(line string) string {
		return "# " + blob[:size/2] + "\n" + strings.Repeat(line, size/2/len(line))
	}
	for name, texts := range map[string][3]string{
		"one line of many changed":   {entries, strings.Replace(entries, "Entry 777 ", "Entry 0777 ", 1), strings.Replace(entries, "Entry 777 ", "Entry 0777 ", 1)},
		"every line changed":         {entries, strings.ReplaceAll(entries, " a month", " a year"), strings.ReplaceAll(entries, " a month", " a year")},
		"in another order":           {entries, strings.Join(shuffled, ""), strings.Join(shuffled, "")},
		"short lines without a clue": {random(), random(), random()},
		"one line":                   {blob, "First " + blob[:size/2] + "new " + blob[size/2:], "First " + blob[:size/2] + "new " + blob[size/2:]},
		"below one long heading":     {below("yes\n"), below("no\n"), below("no\n")},
		"a clock on every line":      {clock(3), clock(4), clock(4)},
	} {
		held := Hold(page(texts[0]))
		held.At = time.Unix(1e9, 0)
		read := func(text string) Content { return Content{At: held.At.Add(time.Hour), Markdown: text} }
		start := time.Now()
		checked := Check(held, read(texts[1]))
		middle := time.Now()
		confirmed := Confirm(held, read(texts[1]), read(texts[2]))
		end := time.Now()
		shown, err := json.Marshal(confirmed.Difference)
		if err != nil {
			t.Fatal(err)
		}
		memory, _ := json.Marshal(confirmed.Held.Memory)
		t.Logf("%s: %s in %v, %s in %v; a difference of %d bytes, a memory of %d", name, checked.Verdict, middle.Sub(start), confirmed.Verdict, end.Sub(middle), len(shown), len(memory))
		if len(shown) > 200_000 || len(memory) > 1<<20 {
			t.Errorf("%s: a difference of %d bytes and a memory of %d", name, len(shown), len(memory))
		}
		if end.Sub(start) > time.Minute {
			t.Errorf("%s: comparing took %v", name, end.Sub(start))
		}
	}
}
