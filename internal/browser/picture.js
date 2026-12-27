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
		// Much of a page is loaded, or faded in, once it is scrolled to.
		const end = Math.min(page.scrollHeight, ask.most);
		for (const e of matching(["img[loading=lazy], iframe[loading=lazy]"])) {
			if (e.getBoundingClientRect().top + scrollY < end) e.loading = "eager";
		}
		for (let y = innerHeight; y < end; y += innerHeight) {
			page.scrollTo({top: y, behavior: "instant"});
			await within(200, frame().then(frame));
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

	// What it says, line by line, as those know who compare it with another one.
	const lines = new Map();
	let texts = 0;
	for (const root of roots) {
		for (const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT); walk.nextNode() && texts < 20_000;) {
			const node = walk.currentNode;
			let block = node.parentElement;
			if (!block || !node.data.trim() || !block.checkVisibility({opacityProperty: true, visibilityProperty: true})) continue;
			texts++;
			while (block.parentElement && ["inline", "contents"].includes(getComputedStyle(block).display)) block = block.parentElement;
			const range = document.createRange();
			range.selectNodeContents(node);
			const r = range.getBoundingClientRect();
			const [first, ...more] = range.getClientRects(), last = more.at(-1) ?? first;
			// A font's letters have room above and below them that reaches into the next lines.
			const room = (first?.height ?? 0) / 4;
			if (!seen({left: r.left, right: r.right, width: r.width, top: r.top + room, bottom: r.bottom - room, height: r.height})) continue;
			const line = lines.get(block) ?? {text: "", left: Infinity, top: Infinity, right: 0, bottom: 0};
			// Two that stand apart are words of their own, with or without a space between them.
			const apart = line.last && (first.left - line.last.right > 2 || first.top >= line.last.bottom);
			lines.set(block, {
				text: line.text + (apart ? " " : "") + node.data, last,
				left: Math.min(line.left, r.left - left), top: Math.min(line.top, r.top - top),
				right: Math.max(line.right, r.right - left), bottom: Math.max(line.bottom, r.bottom - top),
			});
		}
	}
	part.lines = [...lines.values()].filter((l) => l.text.length <= ask.longest).slice(0, ask.lines).map((l) => ({
		text: l.text, x: Math.floor(l.left), y: Math.floor(l.top), width: Math.ceil(l.right) - Math.floor(l.left), height: Math.ceil(l.bottom) - Math.floor(l.top),
	}));
	return part;
}
