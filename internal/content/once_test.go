package content

import "testing"

func TestWhatIsSaidTwiceIsWrittenOnce(t *testing.T) {
	const eye, ear = `<span aria-hidden="true">`, `<span class="vh-1x">`
	inMarkdown{
		"a time":                   {ear + `1 hour ago</span> ` + eye + `1h</span>`, "1 hour ago"},
		"a date":                   {eye + `17 Dec</span> ` + ear + `17 December</span>`, "17 December"},
		"units on their own":       {`<p>Prep 1 ` + ear + `hour</span> ` + eye + `hr</span> for $9` + eye + `/mo.</span>` + ear + ` per month</span>`, "Prep 1 hour for $9 per month"},
		"a length":                 {eye + `0:58</span>` + ear + `A cat. 00:00:58, play video</span>`, "A cat. 00:00:58, play video"},
		"a price in pieces":        {ear + `$19.99</span>` + eye + `$19<sup>99</sup></span>`, "$19.99"},
		"a price with other signs": {`<p>` + eye + `$65.00</span>` + ear + `Price $ 65.00</span>`, "Price $ 65.00"},
		"two prices": {
			eye + `$10</span> ` + eye + `–</span> ` + eye + `$20</span>` + ear + `Price range: $10 through $20</span>`, "Price range: $10 through $20"},
		"several in a row": {eye + `2.4</span>` + eye + `★★☆</span>` + eye + `(66)</span>` + ear + `2.4 out of 5 stars, 66 reviews</span>`, "2.4 out of 5 stars, 66 reviews"},

		"another number":        {ear + `Rated 4.8 of 5</span> ` + eye + `4.8 / 10</span>`, "Rated 4.8 of 5 4.8 / 10"},
		"another word":          {ear + `7 days ago</span> ` + eye + `19 Dec</span>`, "7 days ago 19 Dec"},
		"another order":         {ear + `2 of 10</span> ` + eye + `10 / 2</span>`, "2 of 10 10 / 2"},
		"nothing beside it":     {`<p>1 hour ago</p><p>` + eye + `1h</span></p>`, "1 hour ago\n\n1h"},
		"a letter of a word":    {`<p>` + eye + `T</span>` + ear + `he train</span>`, "The train"},
		"a link":                {`<a href="/a" aria-hidden="true">Read</a> ` + ear + `Read 5 comments</span>`, "[Read](https://example.com/a) Read 5 comments"},
		"the title of a list":   {`<h3 aria-hidden="true">Explore</h3><ul><li><a href="/a">Explore all</a></ul>`, "### Explore\n\n- [Explore all](https://example.com/a)"},
		"a value in a table":    {`<table><tr><th>a<th>b<tr><td aria-hidden="true">5<td>5</table>`, "| a | b |\n|---|---|\n| 5 | 5 |"},
		"both are only for one": {eye + `1h</span> ` + eye + `1 hour</span>`, "1h 1 hour"},
	}.try(t)
}
