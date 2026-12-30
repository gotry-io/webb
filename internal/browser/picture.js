// Readies a page for its picture, in two steps (docs/design/screenshots.md).
async (ask) => {
	const frame = () => new Promise((done) => requestAnimationFrame(done));
	const within = (time, ...all) => Promise.race([Promise.allSettled(all), new Promise((done) => setTimeout(done, time))]);
	const roots = [document];
	for (const root of roots) for (const e of root.querySelectorAll("*")) if (e.shadowRoot) roots.push(e.shadowRoot);
	const matching = (selectors) => {
		const found = new Set();
		for (const s of selectors ?? []) for (const root of roots) for (const e of root.querySelectorAll(s)) found.add(e);
		return [...found];
	};
	const page = document.scrollingElement ?? document.documentElement;

	if (ask.do === "pass") {
		// Much of a page is loaded, or faded in, once it is scrolled to. The page learns what is
		// seen with a frame, and some give up on what is out of sight before they are done.
		const rested = () => frame().then(frame).then(() => new Promise((done) => requestIdleCallback(done)));
		const end = Math.min(page.scrollHeight, ask.most);
		for (const e of matching(["img[loading=lazy], iframe[loading=lazy]"])) {
			if (e.getBoundingClientRect().top + scrollY < end) e.loading = "eager";
		}
		for (let y = innerHeight; y < end; y += innerHeight) {
			page.scrollTo({top: y, behavior: "instant"});
			await within(ask.dwell, rested());
		}
		page.scrollTo({top: 0, behavior: "instant"});
		return {};
	}

	const rest = new CSSStyleSheet();
	rest.replaceSync("*, ::before, ::after { caret-color: transparent !important }");
	for (const root of roots) root.adoptedStyleSheets = [...root.adoptedStyleSheets, rest];
	for (const e of matching(ask.exclude)) {
		for (const [name, value] of [["animation", "none"], ["transition", "none"], ["opacity", "0"]]) e.style.setProperty(name, value, "important");
	}
	await within(ask.patience,
		document.fonts.ready,
		...matching(["img"]).filter((i) => i.complete && i.naturalWidth > 0).map((i) => i.decode()),
		...matching(["video"]).filter((v) => v.readyState > 0).map((v) => new Promise((done) => {
			v.pause();
			v.addEventListener("seeked", done, {once: true});
			v.currentTime = 0;
		})));
	for (const root of roots) for (const a of root.getAnimations()) {
		if (a.timeline !== document.timeline) continue; // it goes on as the page is scrolled
		try {
			if (a.effect.getComputedTiming().endTime === Infinity) a.cancel(); else a.finish();
		} catch { /* it has no end to go to */ }
	}

	// The part of the page to take: the window, all of it, or what include names.
	let part = {x: 0, y: 0, width: innerWidth, height: innerHeight};
	if (ask.whole) part = {x: 0, y: 0, width: page.scrollWidth, height: page.scrollHeight};
	if (ask.include?.length) {
		const boxes = matching(ask.include).filter((e) => getComputedStyle(e).visibility === "visible")
			.map((e) => e.getBoundingClientRect()).filter((r) => r.width > 0 && r.height > 0);
		if (!boxes.length) return {why: "no element of the page matches include, or those that do are not shown"};
		const x = Math.max(0, Math.floor(Math.min(...boxes.map((r) => r.left)) + scrollX));
		const y = Math.max(0, Math.floor(Math.min(...boxes.map((r) => r.top)) + scrollY));
		part = {
			x, y,
			width: Math.min(page.scrollWidth, Math.ceil(Math.max(...boxes.map((r) => r.right)) + scrollX)) - x,
			height: Math.min(page.scrollHeight, Math.ceil(Math.max(...boxes.map((r) => r.bottom)) + scrollY)) - y,
		};
		if (part.width <= 0 || part.height <= 0) return {why: "the elements that match include lie outside of the page"};
	}
	const [left, top] = ask.whole ? [part.x - scrollX, part.y - scrollY] : [0, 0]; // of the picture in the window
	const seen = (r) => r.width > 0 && r.height > 0 && r.right > left && r.bottom > top && r.left < left + part.width && r.top < top + part.height;
	const came = (i) => i.complete && (!i.currentSrc || i.naturalWidth > 0);
	part.lacks = matching(["img"]).filter((i) => !came(i) && seen(i.getBoundingClientRect())).length +
		[...document.fonts].filter((f) => f.status === "loading" || f.status === "error").length;

	// What it says: each text that is to be seen, with the block it stands in, where it is, and
	// where its first line begins and its last one ends. Texts that are written in rows come row
	// by row where each of them is wanted, and images with the words that stand for them.
	const rows = function* (node) {
		if (!ask.each || !node.data.includes("\n") || !getComputedStyle(node.parentElement).whiteSpace.startsWith("pre")) return yield [0, node.data.length];
		for (let from = 0, to; from < node.data.length; from = to) {
			to = node.data.indexOf("\n", from) + 1 || node.data.length;
			if (node.data.slice(from, to).trim()) yield [from, to];
		}
	};
	const said = function* () {
		let texts = 0;
		for (const root of roots) {
			for (const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT | (ask.each ? NodeFilter.SHOW_ELEMENT : 0)); walk.nextNode() && texts < 20_000;) {
				const node = walk.currentNode, image = node.nodeType === 1;
				let block = image ? node : node.parentElement;
				if (image ? node.localName !== "img" || !node.alt.trim() : !block || !node.data.trim()) continue;
				if (!block.checkVisibility({opacityProperty: true, visibilityProperty: true})) continue;
				if (block.localName === "details" && !block.open) continue; // it is seen, and the text right in it is not
				if (image) {
					const r = node.getBoundingClientRect();
					if (seen(r)) yield {text: node.alt, block, r, first: r, last: r};
					continue;
				}
				while (block.parentElement && ["inline", "contents"].includes(getComputedStyle(block).display)) block = block.parentElement;
				for (const [from, to] of rows(node)) {
					if (++texts > 20_000) return;
					const range = document.createRange(), text = node.data.slice(from, to);
					// A mark around a word leaves out the space behind it.
					range.setStart(node, ask.each ? to - text.trimStart().length : from);
					range.setEnd(node, ask.each ? from + text.trimEnd().length : to);
					const r = range.getBoundingClientRect();
					const [first, ...more] = range.getClientRects();
					// A font's letters have room above and below them that reaches into the next lines.
					const room = (first?.height ?? 0) / 4;
					if (!seen({left: r.left, right: r.right, width: r.width, top: r.top + room, bottom: r.bottom - room, height: r.height})) continue;
					yield {text, block, r, first, last: more.at(-1) ?? first};
				}
			}
		}
	};
	const placed = (l) => ({
		text: l.text, on: l.on, x: Math.floor(l.left), y: Math.floor(l.top), width: Math.ceil(l.right) - Math.floor(l.left), height: Math.ceil(l.bottom) - Math.floor(l.top),
	});
	// Two in a block that stand apart are words of their own, with or without a space between them.
	const apart = (last, first) => first.left - last.right > 2 || first.top >= last.bottom;
	if (ask.each) { // for who looks for one of them
		part.lines = [];
		let before = null, letters = 0;
		for (const t of said()) {
			if (t.text.length > ask.longest) continue;
			if (part.lines.length === ask.lines || (letters += t.text.length) > ask.letters) break;
			part.lines.push(placed({
				text: t.text, on: before?.block === t.block && !apart(before.last, t.first),
				left: t.r.left - left, top: t.r.top - top, right: t.r.right - left, bottom: t.r.bottom - top,
			}));
			before = t;
		}
		return part;
	}
	const lines = new Map(); // by their blocks, for who compares it with another one
	for (const {text, block, r, first, last} of said()) {
		const line = lines.get(block) ?? {text: "", left: Infinity, top: Infinity, right: 0, bottom: 0};
		lines.set(block, {
			text: line.text + (line.last && apart(line.last, first) ? " " : "") + text, last,
			left: Math.min(line.left, r.left - left), top: Math.min(line.top, r.top - top),
			right: Math.max(line.right, r.right - left), bottom: Math.max(line.bottom, r.bottom - top),
		});
	}
	part.lines = [...lines.values()].filter((l) => l.text.length <= ask.longest).slice(0, ask.lines).map(placed);
	return part;
}
