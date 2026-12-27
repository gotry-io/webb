# Documents and feeds

A document is turned into an HTML page and then read as any page is ([reading.md](reading.md)): the same formats, selectors, links and failures. `raw` is the text as it was sent for CSV files and feeds, and that page for the others.

| Kind | Recognized by | Becomes |
|---|---|---|
| PDF | `%PDF-` at its start | [headings, paragraphs, lists, tables, links](#pdf) |
| Word (`.docx`) | a ZIP file with `word/document.xml` | [headings, paragraphs, lists, tables, links, emphasis, notes](#texts) |
| Excel (`.xlsx`) | a ZIP file with `xl/workbook.xml` | a heading and a table for each visible sheet, values as Excel shows them, dates without a format of their own as `2026-06-01`; where cells link to is left out |
| PowerPoint (`.pptx`) | a ZIP file with `ppt/presentation.xml` | a heading for each slide's title, then its text and tables |
| OpenDocument (`.odt`, `.ods`, `.odp`) | a ZIP file with `META-INF/manifest.xml` and `content.xml` | the same as Word, Excel and PowerPoint, with the links of cells |
| RTF | `{\rtf` at its start | the same as Word |
| E-book (`.epub`) | a ZIP file with `META-INF/container.xml` | [its chapters, each a section](#books) |
| CSV | the type `text/csv` or `text/tab-separated-values` | a table |
| Feed | an RSS, Atom or RDF root element, or JSON Feed's version | the feed's title, then each entry's title with its link, date, author and content |

What a file holds decides, whatever type the server names. The older binary Office formats (`.doc`, `.xls`, `.ppt`) are `unsupported_type`. A document that is protected by a password or against being copied is `refused`, one that is damaged is `unsupported_type`, and one whose page would be larger than 10 MB is `too_large`: no document is cut short without a word. A page of HTML that is sent as a spreadsheet, as programs do for Excel to open it, is read as the page it is.

## Texts

Word, OpenDocument and RTF files say what each paragraph is, and webb reads that rather than how it looks:

- **Headings** are those the document's outline has, by the level of their style in whatever language the program was. They keep the numbers that the program gives them, as in `4.2 Payment`, since the text refers to them.
- **Lists** go on with their numbers after a paragraph between two items.
- **Footnotes and endnotes** stand at the end of the page in one list, and the text refers to them as `¹`. A program may begin to count anew on each page of paper. A page here has one end, so they are counted through.
- **A table of contents** is navigation, as a list of a page's headings is. It leads to pages of paper by their numbers, and those change without a change of the text. So it is left out of the main content, and is there with [`content: all`](reading.md#main-content).
- **What a reader does not see** is left out: comments, deleted and hidden text. So are the lines at the top and the bottom of each page of paper, the notes of a speaker, and the pictures. Formulas are written as [TeX](reading.md#markdown) from OpenDocument files and books, and are missing from the others.

## Books

An e-book is a list of small pages, and the order in which to read them.

- **Its chapters come in that order**, each a `section` of one page, and all of it is the page's main content. A chapter that is named twice is read where it comes first.
- **Its table of contents** is a `nav`, and as with other documents left out of the main content.
- **Links within the book** keep their text and lose their address. Nothing outside of the book has it. A picture leaves the text that stands for it, for the same reason.
- **What it says about itself** becomes the page's title, author, language and description, when it was `published`, and `modified`.
- **It is read whole or not at all.** A chapter that is missing or damaged fails the book as `unsupported_type`, and one that is encrypted is `refused`. Fonts are often made unreadable to other programs, which keeps nobody from reading the text.

A book is long. *Moby Dick* is 1.3 MB of Markdown, and a manual of a thousand printed pages 0.9 MB:

- **A scrape** gives it whole. `include` gives a part of it, such as `section:nth-of-type(12)`.
- **An assistant** gets it in [parts](mcp.md#long-answers) of 30,000 bytes, and with the first of them which chapters are in each.
- **A monitor** compares it line by line as it does any page. A new edition of a manual shows what was changed in it.
- **One of more than 10 MB** as a page is `too_large`, as any page is. Of twelve books of different kinds two were: a textbook of mathematics, and a programming language's whole documentation, 54 MB unpacked. Both are on the web as pages too.

## PDF

A PDF says where each piece of text stands and in which font, and not what it is. webb derives the rest:

- **Lines** from letters at the same height, and **paragraphs** from lines the usual distance apart. A word divided at a line's end is joined, and so is a paragraph that goes on in the next column or page.
- **Headings** from lines larger than the document's usual size, the largest first, and from short bold lines that stand alone.
- **Tables** from lines whose parts stand in the same columns. A table without columns to tell apart, as most forms are, becomes text.
- **Links** from the document's own.
- What repeats at the top or the bottom of most pages, and page numbers, are left out.

A page that is only an image has no text, and webb does not recognize text in images. A document of such pages is `empty` and says so, and one that has some is read with a [warning](reading.md#warnings) that names them.

The `title` is the document's own, and `page_count` says how many pages a PDF has.

### Its pages

Whoever quotes a PDF needs the page. So the Markdown says where each one but the first begins, in a comment that a rendered page does not show:

```
The rates for 2027 are in the table below.

<!-- page 12 -->

## Exceptions
```

- **The mark stands before the first paragraph, item or table that begins on the page.** What goes on over the end of a page is read in one piece and belongs to the page it begins on. A page on which nothing begins has no mark. In a list the mark ends the item before, since a comment between two items would make two lists of them.
- **Pages are counted from the first of the file,** as the [address of a page](https://www.rfc-editor.org/rfc/rfc8118.txt) counts them: page 12 is `report.pdf#page=12`, whatever number is printed on it. That is what a reader's program shows, and what Claude's [citations](https://platform.claude.com/docs/en/build-with-claude/citations) count.
- **The mark is always there, and no option asks for it.** A model that is asked for its source, and whoever looks a passage up, need it and would not know of an option. In a document of text it takes less than one character of a hundred, and a program that indexes the text leaves comments out, or keeps the page with the passage. `exclude_lines` with `/^<!-- page/` leaves out those that stand on a line of their own, which are all but those in lists.
- **A monitor reads without them.** A paragraph that is added on page 3 moves the breaks of all pages after it, and none of these is a change.

`pdf_pages` as an [option](api.md#reading-a-page) reads some of the pages: `12`, `3-12`, or `300-` for all from one on. That is for a manual of which a chapter is wanted, and for one of more than 5,000 pages, which are the most that are read at a time. The marks and the warnings keep the numbers of the document, and `page_count` is still how many it has: whoever asked for `3-12` and reads that there are 214 knows what was left out. What repeats on most pages is only seen where several are read, so a page read alone shows its header.

Other tools mark pages when asked (December 2026): Firecrawl with `<!-- page 12 -->`, Marker with the number and a line of hyphens, PyMuPDF4LLM with `--- end of page=11 ---`, Docling with a text of one's own that holds no number. LlamaParse separates them with `---` unless told otherwise.

## Safety

Documents are parsed within limits, and one that goes over fails as `too_large`, whatever it is that its author repeats in it:

| | At most |
|---|---|
| The page a document becomes, counted while it is written | 10 MB |
| The parts of a ZIP file | 50,000, unpacked 128 MB together |
| Elements, texts and attributes of the parts that are read at a time | 2 million, 200 in one another |
| Groups of an RTF file | 200 in one another |
| Entries of a feed, authors of one | 100,000 |
| Fields of a CSV file | 5 million |
| Letters of one page of a PDF | 500,000 |
| Memory PDFium takes for a PDF | [256 MB](#the-memory-of-a-pdf) |
| Cells of a row, characters of a number format | 16,384 and 255, as in Excel |
| Text of a cell | 256 KB. Excel allows 32,767 characters |
| Sheets of a workbook, number formats | 10,000 each |

Large documents are read [one at a time](reading.md#limits), as large pages are.

What a document refers to is looked for in the document alone. A name that leads out of its ZIP file finds nothing there, no part is written to a disk, and no address in it is asked for. Entities that a document defines itself are not put in their places, so none can grow in them.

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

It adds about 11 MB to the executable. The other documents are XML that webb reads itself, and RTF is text. Excel files go through `excelize`, because showing a number as its format says is most of the work.

## Which kinds

What webb reads is what the web has. Common Crawl counts files by what they hold ([its statistics](https://commoncrawl.github.io/cc-crawl-statistics/plots/mimetypes), December 2026):

| | Of 100,000 pages |
|---|---|
| PDF | 857 |
| `.docx`, `.csv` | 2.7, 2.6 |
| `.xlsx`, `.epub`, `.doc` | 1.6, 1.5, 1.5 |
| `.odt`, `.xls` | 0.9, 0.7 |
| `.rtf`, `.ods` | 0.5, 0.4 |
| `.pptx`, `.ppt` | 0.2, 0.1 |

- **OpenDocument** is what public offices of the European Union and the United Kingdom publish forms and figures in. Presentations are rare, and come with it for a page of code.
- **E-books** are as frequent as Word files of the older kind: public domain libraries, and the manuals that documentation services build for each version.
- **RTF** is what parliaments and courts offer laws and rulings in. It is text by its bytes, so without a reader its commands would be the content of the page.
- **The older binary formats** (`.doc`, `.xls`, `.ppt`) are not read. They are three binary formats with nothing in common with the newer ones, and a library for them would be the largest webb has.
- **Drawings** (`.odg`), books of other forms (`.mobi`, `.fb2`) and mail are not among the hundred kinds that Common Crawl lists.
