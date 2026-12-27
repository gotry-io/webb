// What is read of a page (docs/design/reading.md, Frames): its HTML, in which each frame of
// its own holds its page in `srcdoc` and each text area what it shows, and one that nobody
// sees is `hidden`, and texts that only its style sets apart have a space between them. ask
// is {most, looks, texts, elements, few, compared, frames, deep, thinnest, advertisements,
// late, typed, part, kept}: the most HTML, how many frames and text areas are looked at, and how many
// texts and elements, how few letters are a word that is said anywhere, how many letters are
// gone through for what is said twice, how many frames are filled and how deep in one
// another, what is too thin to be seen, the sizes of advertisements, whether frames that wait
// to be scrolled to may be loaded, and what actions typed into the page. With `part`, a
// selector, only the elements are read that match it and are seen, and `kept` is what
// actions kept of parts, {of, html}, that stands in their place. The answer is `Late` when
// some frames are being loaded, and `Gone` names a part that is not there.
(ask) => {
	const page = {URL: document.location.href, Type: document.contentType};
	if (!document.documentElement) return {...page, Empty: true};

	// Where an element lies, "around" when it is hidden with what is around it, which does not
	// tell a closed tab from what is for nobody, and null when nobody sees it.
	const place = (e) => {
		const view = e.ownerDocument.defaultView, own = view.getComputedStyle(e);
		const hidden = own.visibility !== "visible";
		const itself = !e.parentElement || view.getComputedStyle(e.parentElement).visibility === "visible";
		if (own.display === "none" || own.opacity === "0" || hidden && itself) return null;
		if (!e.checkVisibility()) return "around"; // it takes no place
		const r = e.getBoundingClientRect();
		const thin = Math.min(r.width, r.height) < ask.thinnest;
		return thin || r.right + view.scrollX <= 0 || r.bottom + view.scrollY <= 0 ? null : hidden ? "around" : r;
	};
	const lengths = new Map();
	const length = (e) => {
		if (!lengths.has(e)) lengths.set(e, e.innerText?.length ?? 0);
		return lengths.get(e);
	};
	// Whether an element stands over the page, and is not what the page is built in.
	const over = (e) => {
		const {body, defaultView: view} = e.ownerDocument;
		for (let n = e; n && n !== body; n = n.parentElement) {
			if (view.getComputedStyle(n).position !== "fixed") continue;
			return length(body) - length(n) > Math.max(length(n), 200);
		}
		return false;
	};
	const concealed = (e, own) => {
		const r = place(e);
		if (r === "around") return !e.title.trim() && !e.ariaLabel?.trim();
		if (!r || over(e)) return true;
		return !own && ask.advertisements.some(([w, h]) => w === Math.round(r.width) && h === Math.round(r.height));
	};
	// The document in a frame of the page's own that was loaded, and is one to read.
	const within = (e) => {
		const doc = e.contentDocument; // null for another site's
		if (!doc?.documentElement || !/^(text\/|application\/(json|xhtml\+xml)$)/.test(doc.contentType)) return null;
		if (doc.URL === "about:srcdoc") return e.getAttribute("srcdoc")?.trim() ? doc : null;
		if (!/^https?:/.test(doc.URL) || doc.URL === e.ownerDocument.URL) return null; // a script writes into it
		return doc.defaultView.performance.getEntriesByType("navigation")[0]?.responseStatus >= 400 ? null : doc;
	};

	if (ask.late) {
		const waiting = [...document.querySelectorAll("iframe[loading=lazy]")].slice(0, ask.frames).filter((e) =>
			e.contentDocument?.URL === "about:blank" && e.src.startsWith(location.origin + "/") && !concealed(e, true));
		for (const e of waiting) e.loading = "eager";
		if (waiting.length) return {...page, Late: true};
	}

	// The elements of a part, without those within another. One that is nothing without its
	// table or list stands for the whole of it.
	const parts = (selector) => {
		const shown = [...document.querySelectorAll(selector)].filter((e) => {
			if (!e.checkVisibility({visibilityProperty: true})) return false;
			return getComputedStyle(e).display === "contents" || [...e.getClientRects()].some((r) => r.width > 0 && r.height > 0);
		}).map((e) => e === document.documentElement ? document.body :
			e.closest(e.matches("tbody, thead, tfoot, tr, td, th, caption") ? "table" : e.matches("li, dt, dd") ? "ul, ol, menu, dl" : "*") ?? e);
		return [...new Set(shown)].filter((e, _, all) => !all.some((other) => other !== e && other.contains(e)));
	};
	const only = ask.part ? parts(ask.part) : null;
	if (only && !only.length) return {...page, Gone: ask.part};
	const places = new Map(); // what stands in the place of an element
	for (const {of, html} of ask.kept) {
		const own = parts(of);
		if (!own.length) return {...page, Gone: of};
		for (const [i, e] of own.entries()) {
			let to = e, all = i ? "" : html;
			for (const [other, had] of places) {
				if (!other.contains(to) && !to.contains(other)) continue;
				places.delete(other);
				all = had + all;
				if (other.contains(to)) to = other;
			}
			places.set(to, all);
		}
	}

	// Where a space belongs: between two texts that nothing in the HTML keeps apart and a
	// reader sees apart, since the page's style makes them items of a row, or one a badge
	// beside the other. Each place is the node before which it goes.
	const inline = new Set("a abbr b bdi bdo button cite data del em font i ins label mark q s small span strong time u".split(" "));
	const beside = (last, next) => {
		let above = next.parentElement, boxes = false;
		while (above && !above.contains(last)) above = above.parentElement;
		if (!above) return null;
		// What lies between a text and what holds both: null when a name keeps it apart, else
		// whether it is taken out of the line.
		const taken = (e) => {
			let out = false;
			for (; e !== above; e = e.parentElement) {
				if (!inline.has(e.localName) && !e.localName.includes("-")) return null;
				const own = e.ownerDocument.defaultView.getComputedStyle(e);
				boxes ||= !/^(inline|contents)$/.test(own.display);
				out ||= /^(absolute|fixed)$/.test(own.position);
			}
			return out;
		};
		const one = taken(last.parentElement), other = taken(next.parentElement);
		if (one === null || other === null || !boxes) return null;
		const range = next.ownerDocument.createRange();
		const box = (text, from) => {
			range.setStart(text, from);
			range.setEnd(text, from + 1);
			return range.getBoundingClientRect();
		};
		const a = box(last, last.length - 1), b = box(next, 0);
		if (a.height && b.height && one === other) {
			const row = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > Math.min(a.height, b.height) / 2;
			if (row && Math.max(b.left - a.right, a.left - b.right) < b.height / 8) return null;
		}
		let to = next;
		while (to.parentNode !== above) to = to.parentNode;
		return to;
	};
	const begins = /^[^\s.,;:!?)\]}、。，；：！？）】」』]|^[^\s\p{L}\p{N}]+[\p{L}\p{N}]/u; // something, and is no full stop
	const spaces = (doc) => {
		const places = [], all = doc.createTreeWalker(doc.body ?? doc.documentElement, 5);
		let last = null, left = ask.texts;
		for (let n = all.nextNode(); n && left > 0; n = all.nextNode()) {
			if (n.nodeType === 1) {
				if (!inline.has(n.localName) && !n.localName.includes("-")) last = null;
				continue;
			}
			if (!n.data) continue;
			const to = last && begins.test(n.data) && !n.parentElement.closest("pre, textarea, script, style, svg, math") ? (left--, beside(last, n)) : null;
			if (to) places.push(to);
			last = /\S$/.test(n.data) ? n : null;
		}
		return places;
	};

	// What nobody sees and is said again where it is seen: a page can have a part once for a
	// phone and once for a wide window, of which its style shows one.
	const twice = (doc) => {
		const main = doc.querySelector("main, [role=main]"), view = doc.defaultView;
		const other = "script, style, template, noscript, svg, nav" + (main ? "" : ", header, footer");
		const letters = (text) => text.toLowerCase().replace(/[^\p{L}\p{N}]+/gu, "");
		const unseen = new Set();
		// What an element says, with its pictures, and where it leads.
		const said = (root, skips) => {
			const texts = [], ways = new Set();
			const all = doc.createTreeWalker(root, 5, (n) => n.nodeType === 3 || !n.matches(other) && !skips?.(n) ? 1 : 2);
			for (let n = all.currentNode; n; n = all.nextNode()) {
				if (n.nodeType === 3) texts.push(n.data);
				else if (n.localName === "img") texts.push(n.alt);
				else if (n.localName === "a" && n.href) ways.add(n.href);
			}
			return {text: letters(texts.join("")), ways};
		};
		let left = ask.elements;
		const page = said(main ?? doc.body ?? doc.documentElement, (e) => {
			if (left-- <= 0 || view.getComputedStyle(e).display !== "none") return false;
			unseen.add(e);
			return true;
		});
		if (left <= 0 || !unseen.size) return [];
		const same = (a, b) => b && !unseen.has(b) && letters(b.textContent) === a;
		const again = [], tables = new Map();
		let compared = 0;
		for (const e of unseen) {
			const own = said(e), cells = e.matches("td, th") && e.closest("table");
			if (![...own.ways].every((to) => page.ways.has(to))) {
				if (cells) tables.set(cells, null);
				continue;
			}
			if (cells) { // a row keeps its columns, so all of them go or none
				const beside = [...e.parentElement.cells ?? []].some((c) => !unseen.has(c) && letters(c.textContent).includes(own.text));
				if (!beside) tables.set(cells, null);
				else if (tables.get(cells) !== null) tables.set(cells, [...tables.get(cells) ?? [], e]);
			} else if (own.text.length < ask.few) {
				if (own.text && (same(own.text, e.previousElementSibling) || same(own.text, e.nextElementSibling))) again.push(e);
			} else if ((compared += page.text.length) <= ask.compared && page.text.includes(own.text)) again.push(e);
		}
		return [...again, ...[...tables.values()].flatMap((cells) => cells ?? [])];
	};

	const quoted = (text) => text.replaceAll("&", "&amp;").replaceAll('"', "&quot;");
	const escaped = (text) => text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
	// What changes is marked by an attribute that the page cannot know, and which is gone again
	// before one of its scripts runs. A style that a script has set is written behind it.
	const mark = "webb-" + Math.random().toString(36).slice(2), attributes = `(?:\\s=?[^\\s=>]+="[^"]*")*`;
	const marked = new RegExp(`(<[a-z][^\\s>]*${attributes}) ${mark}="(\\d+)"(${attributes})(>[^<]*(?=</textarea>))?`, "g");
	const bare = (text) => text.replace(/\s+/g, ""), typed = new Set(ask.typed.map(bare));
	let {looks, frames: left} = ask, size = 0;
	const written = (doc, deep) => {
		// Some frameworks write what is typed into the page's HTML, and a password is not to be kept.
		if (ask.typed.length) for (const e of doc.querySelectorAll("input[type=password]")) e.removeAttribute("value");
		const changes = [], hide = (tag, rest) => `${tag} hidden=""${rest}`;
		const change = (e, to) => {
			e.setAttribute(mark, changes.length);
			changes.push([e, to]);
		};
		for (const e of doc.querySelectorAll("iframe, frame")) {
			if (looks-- <= 0) break;
			const own = within(e);
			if (concealed(e, own)) {
				if (!e.hidden) change(e, hide);
			} else if (own && deep < ask.deep && left > 0) {
				left--;
				change(e, (tag) => {
					const text = quoted(`<base href="${quoted(own.baseURI)}">` + written(own, deep + 1));
					if (size + text.length > ask.most) return tag;
					size += text.length;
					return `${tag.replace(/\ssrcdoc="[^"]*"/, "")} srcdoc="${text}"`;
				});
			}
		}
		for (const e of [...doc.querySelectorAll("textarea")].slice(0, ask.looks)) {
			const text = e.value;
			if (!e.readOnly && e.ariaReadOnly !== "true" && (!place(e) || over(e))) {
				if (e.defaultValue && !e.hidden) change(e, hide);
			} else if (text !== e.defaultValue && !typed.has(bare(text))) {
				change(e, (tag, rest) => {
					size += text.length;
					return !rest || size > ask.most ? tag + rest : `${tag}>\n${escaped(text)}`;
				});
			}
		}
		for (const e of twice(doc)) if (!e.hidden && !e.hasAttribute(mark)) change(e, (tag, rest) => `${tag} hidden="twice"${rest}`);
		const between = spaces(doc).map((to) => to.parentNode.insertBefore(doc.createTextNode(" "), to));
		const around = deep > 0 ? [] : [...places.keys()].flatMap((e, i) => {
			const ends = [doc.createComment(`${mark}:${i}`), doc.createComment(`/${mark}`)];
			e.before(ends[0]);
			e.after(ends[1]);
			return ends;
		});
		let html = deep === 0 && only ? only.map((e) => e.outerHTML).join("") : doc.documentElement.outerHTML;
		for (const n of [...between, ...around]) n.remove();
		for (const [e] of changes) e.removeAttribute(mark);
		if (around.length) {
			const kept = [...places.values()];
			html = html.replace(new RegExp(`<!--${mark}:(\\d+)-->[^]*?<!--/${mark}-->`, "g"), (_, i) => kept[i]);
		}
		if (deep === 0) size = html.length;
		return changes.length && size <= ask.most ? html.replace(marked, (_, tag, i, more, rest) => changes[i][1](tag + more, rest ?? "")) : html;
	};
	const html = written(document, 0);
	if (size > ask.most) return {...page, HTML: ""};
	if (!only) return {...page, HTML: "<!DOCTYPE html>" + html};
	const levels = only.flatMap((e) => [e, ...e.querySelectorAll("h1, h2, h3, h4, h5, h6")]).map((e) => +/^h([1-6])$/.exec(e.localName)?.[1] || 7);
	const first = Math.min(...levels);
	return {...page, HTML: html, Heading: first > 6 ? 3 : Math.max(first - 1, 2)};
}
