# Documents and feeds

A document is turned into an HTML page and then read as any page is ([reading.md](reading.md)): the same formats, selectors, links and failures. `raw` is that page for a PDF or an Office document, and the text as it was sent for the others.

| Kind | Recognized by | Becomes |
|---|---|---|
| PDF | `%PDF-` at its start | [headings, paragraphs, lists, tables, links](#pdf) |
| Word (`.docx`) | a ZIP file with `word/document.xml` | headings, paragraphs, lists, tables, links, emphasis |
| Excel (`.xlsx`) | a ZIP file with `xl/workbook.xml` | a heading and a table for each visible sheet, values as Excel shows them, dates without a format of their own as `2026-06-01`; where cells link to is left out |
| PowerPoint (`.pptx`) | a ZIP file with `ppt/presentation.xml` | a heading for each slide's title, then its text and tables |
| CSV | the type `text/csv` or `text/tab-separated-values` | a table |
| Feed | an RSS, Atom or RDF root element, or JSON Feed's version | the feed's title, then each entry's title with its link, date, author and content |

What a file holds decides, whatever type the server names. The older binary Office formats (`.doc`, `.xls`, `.ppt`) are `unsupported_type`. A document that is protected by a password is `refused`, one that is damaged is `unsupported_type`, and one whose page would be larger than 10 MB is `too_large`: no document is cut short without a word.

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
| Elements, texts and attributes of a part | 2 million, 200 in one another |
| Entries of a feed, authors of one | 100,000 |
| Fields of a CSV file | 5 million |
| Letters of one page of a PDF | 1 million |
| Cells of a row, characters of a number format | 16,384 and 255, as in Excel |
| Text of a cell | 256 KB. Excel allows 32,767 characters |
| Sheets of a workbook, number formats | 10,000 each |

The library for Excel files takes most parts of a workbook apart whole, and knows neither the time nor how much it builds. So webb goes through a workbook once before the library does, and sees that what it does in one piece is small. A text that many cells share is kept once and put into the page where it is shown, since the library would copy it for each of them.

A PDF is read by PDFium, the library Chromium uses, compiled to WebAssembly and run inside webb by a runtime that gives it memory and nothing else: no file, no network and no environment. Each document gets an instance of its own with at most 512 MB, which ends when the page's time is up. Loading PDFium takes about a second on several cores, so it is loaded for the first PDF and kept: it holds about 60 MB from then on.

## Why PDFium

| | Text and positions | License | Without cgo |
|---|---|---|---|
| PDFium in WebAssembly (`go-pdfium` with `wazero`) | what Chromium sees | MIT and Apache-2.0, PDFium itself BSD-3-Clause and Apache-2.0 | yes |
| `ledongthuc/pdf` | reads the words of LaTeX papers without the spaces between them, and no links | BSD-3-Clause | yes |
| MuPDF (`go-fitz`) | very good | AGPL | no |
| `pdftotext` | very good | GPL, a program to install | separate |

It adds about 11 MB to the executable. Word and PowerPoint files are XML that webb reads itself. Excel files go through `excelize`, because showing a number as its format says is most of the work.
