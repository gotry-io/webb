// What is read of a page (docs/design/reading.md, Frames): its HTML, in which each frame of
// its own holds its page in `srcdoc` and each text area what it shows, and one that nobody
// sees is `hidden`. ask is {most, looks, frames, deep, thinnest, advertisements, late, typed}:
// the most HTML, how many frames and text areas are looked at, how many frames are filled and
// how deep in one another, what is too thin to be seen, the sizes of advertisements, whether
// frames that wait to be scrolled to may be loaded, and what actions typed into the page. The
// answer is `Late` when some frames are being loaded.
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

	const quoted = (text) => text.replaceAll("&", "&amp;").replaceAll('"', "&quot;");
	const escaped = (text) => text.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
	// What changes is marked by an attribute that the page cannot know, and which is gone again
	// before one of its scripts runs. A style that a script has set is written behind it.
	const mark = "webb-" + Math.random().toString(36).slice(2), attributes = `(?:\\s=?[^\\s=>]+="[^"]*")*`;
	const marked = new RegExp(`(<[a-z]+${attributes}) ${mark}="(\\d+)"(${attributes})(>[^<]*(?=</textarea>))?`, "g");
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
		const html = doc.documentElement.outerHTML;
		for (const [e] of changes) e.removeAttribute(mark);
		if (deep === 0) size = html.length;
		return changes.length && size <= ask.most ? html.replace(marked, (_, tag, i, more, rest) => changes[i][1](tag + more, rest ?? "")) : html;
	};
	const html = written(document, 0);
	return {...page, HTML: size > ask.most ? "" : "<!DOCTYPE html>" + html};
}
