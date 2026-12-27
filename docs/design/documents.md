# Documents and feeds

A document is turned into an HTML page and then read as any page is ([reading.md](reading.md)): the same formats, selectors, links and failures. `raw` is that page for a PDF or an Office document, and the text as it was sent for the others.

| Kind | Recognized by | Becomes |
|---|---|---|
| PDF | `%PDF-` at its start | [headings, paragraphs, lists, tables, links](#pdf) |
| Word (`.docx`) | a ZIP file with `word/document.xml` | [headings, paragraphs, lists, tables, links, emphasis, notes](#word) |
| Excel (`.xlsx`) | a ZIP file with `xl/workbook.xml` | a heading and a table for each visible sheet, values as Excel shows them, dates without a format of their own as `2026-06-01`; where cells link to is left out |
| PowerPoint (`.pptx`) | a ZIP file with `ppt/presentation.xml` | a heading for each slide's title, then its text and tables |
| CSV | the type `text/csv` or `text/tab-separated-values` | a table |
| Feed | an RSS, Atom or RDF root element, or JSON Feed's version | the feed's title, then each entry's title with its link, date, author and content |

What a file holds decides, whatever type the server names. The older binary Office formats (`.doc`, `.xls`, `.ppt`) are `unsupported_type`. A document that is protected by a password is `refused`, one that is damaged is `unsupported_type`, and one whose page would be larger than 10 MB is `too_large`: no document is cut short without a word.

## Word

A Word file says what each paragraph is, and webb reads that rather than how it looks:

- **Headings** are those the document's outline has, by the level of their style in whatever language the program was. They keep the numbers that the program gives them, as in `4.2 Payment`, since the text refers to them.
- **Lists** go on with their numbers after a paragraph between two items.
- **Footnotes and endnotes** stand at the end of the page in one list, and the text refers to them as `¹`. A program may begin to count anew on each page of paper. A page here has one end, so they are counted through.
- **A table of contents** is navigation, as a list of a page's headings is. It leads to pages of paper by their numbers, and those change without a change of the text. So it is left out of the main content, and is there with [`content: all`](reading.md#main-content).
- **What a reader does not see** is left out: comments, deleted and hidden text. So are the lines at the top and the bottom of each page of paper, the pictures and the formulas.

## PDF

A PDF says where each piece of text stands and in which font, and not what it is. webb derives the rest:

- **Lines** from letters at the same height, and **paragraphs** from lines the usual distance apart. A word divided at a line's end is joined, and so is a paragraph that goes on in the next column or page.
- **Headings** from lines larger than the document's usual size, the largest first, and from short bold lines that stand alone.
- **Tables** from lines whose parts stand in the same columns. A table without columns to tell apart, as most forms are, becomes text.
- **Links** from the document's own.
- What repeats at the top or the bottom of most pages, and page numbers, are left out.

A page that is only an image has no text, and webb does not recognize text in images. A document of such pages is `empty` and says so, and one that has some is read with a `warning` that names them.

The `title` is the document's own, and `pdf_pages` counts the pages that were read: all of them, at most 5,000, unless the [option](api.md#reading-a-page) of that name asks for the first ones only.

## Safety

Documents are parsed within limits, and one that goes over fails as `too_large`, whatever it is that its author repeats in it:

| | At most |
|---|---|
| The page a document becomes, counted while it is written | 10 MB |
| The parts of a ZIP file, unpacked | 128 MB together |
| Elements, texts and attributes of the parts that are read at a time | 2 million, 200 in one another |
| Entries of a feed, authors of one | 100,000 |
| Fields of a CSV file | 5 million |
| Letters of one page of a PDF | 500,000 |
| Memory PDFium takes for a PDF | [256 MB](#the-memory-of-a-pdf) |
| Cells of a row, characters of a number format | 16,384 and 255, as in Excel |
| Text of a cell | 256 KB. Excel allows 32,767 characters |
| Sheets of a workbook, number formats | 10,000 each |

Large documents are read [one at a time](reading.md#limits), as large pages are.

The library for Excel files takes most parts of a workbook apart whole, and knows neither the time nor how much it builds. So webb goes through a workbook once before the library does, and sees that what it does in one piece is small. A text that many cells share is kept once and put into the page where it is shown, since the library would copy it for each of them.

A PDF is read by PDFium, the library Chromium uses, compiled to WebAssembly and run inside webb by a runtime that gives it memory and nothing else: no file, no network and no environment. Each document gets an instance of its own, which ends when the page's time is up. Loading PDFium takes about a second on several cores, so it is loaded for the first PDF and kept: it holds about 60 MB from then on. For that second it takes up to 500 MB, which webb gives back to the system at once.

### The memory of a PDF

A PDF of 17 KB can have PDFium ask for gigabytes. What people read needs far less:

| | Size | Memory |
|---|---|---|
| A paper of 15 pages | 2 MB | 18 MB, the least there is |
| A scanned book of 568 pages | 25 MB | 44 MB |
| A database's manual of 3,120 pages | 16 MB | 53 MB |
| A language's specification of 2,134 pages | 8 MB | 88 MB |
| A topographic map | 20 MB | 89 MB |

- **A document has 256 MB**, nearly three times what the largest of these took. One that needs more is `too_large`, also where PDFium would go on without a text it had no room for.
- **Two are read at a time.** The others wait for their turn, as long as their page has time. Two that take all they can, and what webb makes of their letters, stay below 1 GB together. That leaves Chromium its part of the 2 GB in [compose.yaml](../../packaging/compose.yaml).
- **The memory is reserved from the system at its full size**, which fills it only as far as it is used. PDFium has all of it from the beginning, since the runtime lets go of it at the moment a document's time is up, when PDFium could be asking for more. It never moves, and is given back as soon as the document is read. The runtime's own memory is copied to a larger place each time it grows, and the old places wait for Go's garbage collector: a document that takes 512 MB then needs 2 GB.

## Why PDFium

| | Text and positions | License | Without cgo |
|---|---|---|---|
| PDFium in WebAssembly (`go-pdfium` with `wazero`) | what Chromium sees | MIT and Apache-2.0, PDFium itself BSD-3-Clause and Apache-2.0 | yes |
| `ledongthuc/pdf` | reads the words of LaTeX papers without the spaces between them, and no links | BSD-3-Clause | yes |
| MuPDF (`go-fitz`) | very good | AGPL | no |
| `pdftotext` | very good | GPL, a program to install | separate |

It adds about 11 MB to the executable. Word and PowerPoint files are XML that webb reads itself. Excel files go through `excelize`, because showing a number as its format says is most of the work.
