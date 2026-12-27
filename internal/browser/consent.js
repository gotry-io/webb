// Finds what asks a visitor whether the site may keep track of them, and puts it out of the way
// (docs/design/consent.md). ask is {known, mark, named, last}: the selectors of what consent
// platforms put on a page, the attribute that marks an element found, selectors whose elements
// somebody asks for, and whether only a picture is still to be taken. The answer is a selector
// of the first of them that could be seen, and empty when there is none.
(ask) => {
	const {documentElement: html, body} = document;
	if (!html || !body) return "";
	const roots = [document], all = [];
	for (const root of roots) {
		for (const e of root.querySelectorAll("*")) {
			if (all.length < 100_000) all.push(e);
			if (e.shadowRoot) roots.push(e.shadowRoot);
		}
	}
	const matching = (selector) => roots.flatMap((root) => {
		try {
			return [...root.querySelectorAll(selector)];
		} catch {
			return []; // it is one that only webb knows
		}
	});
	const above = (e) => e.parentElement ?? e.getRootNode().host ?? null;
	const within = (e, some) => {
		for (; e; e = above(e)) if (some.has(e)) return true;
		return false;
	};
	const silent = new Set(["script", "style", "noscript", "template", "link", "meta"]);
	const inner = (e) => [...e.shadowRoot?.children ?? [], ...e.querySelectorAll(":scope > *")].filter((n) => !silent.has(n.localName));
	// What an element holds alone, and that alone in its turn.
	const onlyIn = (e) => {
		const some = [];
		for (let only = inner(e); only.length === 1 && some.length < 8; only = inner(only[0])) some.push(only[0]);
		return some;
	};
	// An element and all that is in it, that of its components too.
	const parts = (e) => {
		const some = [e];
		for (const n of some) if (some.length < 5000) some.push(...inner(n));
		return some;
	};
	const said = (some) => some.flatMap((e) => [...e.childNodes, ...e.shadowRoot?.childNodes ?? []])
		.filter((n) => n.nodeType === Node.TEXT_NODE).map((n) => n.data).join(" ").replace(/\s+/g, " ").trim();
	const names = (e) => ["id", "class", "aria-label", "aria-labelledby"].map((key) => e.getAttribute(key) ?? "").join(" ") + " " + e.localName;
	const seen = (e) => {
		const r = e.getBoundingClientRect();
		return r.width * r.height > 0 && e.checkVisibility({visibilityProperty: true});
	};

	// Cookies, in each language that has a word of its own for them.
	const cookies = /cookie|kakor\b|informasjonskaps|eväste|vafrak|küpsis|sīkdat|slapuk|süti|piškot|kolačić|бисквит|куки|çerez|עוגיות|คุกกี้|クッキー|쿠키/i;
	const calls = /cookie|consent|gdpr|dsgvo|rgpd|privacy/i;
	const answers = /accept|agree|allow|reject|declin|refus|deny|consent|polic|priva|necessary|essential|datenschutz/i;
	const controls = "button, [role=button], input[type=button], input[type=submit]";
	const calling = "a:not([href]), a[href^='#'], a[href^='javascript:']"; // links that lead nowhere
	const deciding = /accept|agree|allow|reject|declin|refus|deny/i;
	const answering = (e) => /cookie|consent|gdpr|dsgvo|rgpd/i.test(names(e)) && deciding.test(names(e)); // as the name of a button
	const control = (e) => e.matches(controls) || e.localName.endsWith("-button") ||
		e.matches(calling) && deciding.test(`${names(e)} ${e.getAttribute("href") ?? ""} ${e.textContent}`);
	const foreign = "main, [role=main], article, nav, [role=navigation], input[type=password], input[type=search], video";
	// Whether an element that stays over the page is a site's own question. Other things meet one
	// of these or another, and a banner meets them all.
	const asks = (e) => {
		const outer = above(e), around = [e, ...onlyIn(e), outer, outer && above(outer)].filter((n) => n && n !== body && n !== html);
		const some = parts(e);
		if (!around.some((n) => calls.test(names(n))) && !some.some((n) => n.matches(controls) && answering(n))) return false;
		if (some.some((n) => n.matches(foreign)) || !some.some(control)) return false;
		const text = said(some);
		return text.length < 30_000 && cookies.test(text) &&
			(answers.test(text) || some.some((n) => answers.test(names(n) + " " + (n.getAttribute("href") ?? ""))));
	};
	// What some pages lay under it, or around it, over all the rest: to be looked through, and
	// with nothing else in it.
	const shade = (e) => {
		const r = e.getBoundingClientRect(), style = getComputedStyle(e);
		if (!seen(e) || style.opacity === "0" || r.left > 0 || r.top > 0 || r.right < innerWidth || r.bottom < innerHeight || style.backgroundImage !== "none") return false;
		const through = /^rgba\(.*, (0|0?\.\d+)\)$/.test(style.backgroundColor) || style.opacity < 1 || style.backdropFilter !== "none";
		const some = through ? parts(e).filter((n) => !within(n, found)) : [];
		return through && !said(some) && !some.some((n) => n.matches("img, svg, canvas, video, iframe, object, embed, input, button, a"));
	};

	const found = new Set(matching(ask.known)), fixed = [];
	for (const e of all) {
		if (e === html || e === body || silent.has(e.localName)) continue;
		const style = getComputedStyle(e);
		if (style.position !== "fixed" && style.position !== "sticky" && !e.matches("dialog[open]") || within(e, found)) continue;
		if (asks(e)) found.add(e); else if (style.position === "fixed") fixed.push(e);
	}
	for (const selector of ask.named) {
		const some = matching(selector);
		if (some.length && some.every((e) => within(e, found))) {
			for (const e of found) if (some.some((n) => within(n, new Set([e])))) found.delete(e);
		}
	}

	const first = [...found].find((e) => parts(e).some(seen)), rules = [];
	if ([...found].some((e) => !e.hasAttribute(ask.mark))) rules.push(`[${ask.mark}] { display: none !important }`);
	// One of a platform's can still come while the picture is taken.
	if (ask.last && !ask.named.length) rules.push(`:is(${ask.known}) { display: none !important }`);
	if (first) {
		// Where a page waits for the answer, it cannot be scrolled.
		const locked = (e) => /hidden|clip/.test(getComputedStyle(e).overflowY);
		if (locked(html) || locked(body)) {
			const holder = getComputedStyle(html).overflowY === "visible" ? "body" : "html";
			rules.push(`${holder} { overflow-y: auto !important }`);
			if (holder === "html") rules.push("body { overflow: visible !important }");
		}
		for (const e of [html, body]) if (getComputedStyle(e).position === "fixed") rules.push(`${e.localName} { position: static !important }`);
	}
	for (const e of first ? [...found, ...fixed.filter(shade)] : found) {
		e.setAttribute(ask.mark, "");
		// Nothing else can be used while one is open as a modal dialog. To close it would tell the
		// page that it was answered.
		if (e.matches("dialog:modal")) {
			const {parentNode, nextSibling} = e;
			e.remove();
			parentNode.insertBefore(e, nextSibling);
		}
	}
	if (rules.length) {
		const sheet = new CSSStyleSheet();
		sheet.replaceSync(rules.join("\n"));
		for (const root of roots) root.adoptedStyleSheets = [...root.adoptedStyleSheets, sheet];
	}
	for (const e of found) if (getComputedStyle(e).display !== "none") e.style.setProperty("display", "none", "important");
	if (!first) return "";
	// One without a name is called by what is around it alone, or in it alone.
	const same = [first];
	for (let n = above(first); n && n !== body && inner(n).length === 1; n = above(n)) same.push(n);
	const called = [...same, ...onlyIn(first)].find((n) => n.getAttribute("id") || n.classList.length || n.localName.includes("-")) ?? first;
	const id = called.getAttribute("id");
	return (id ? "#" + CSS.escape(id) : called.localName + [...called.classList].slice(0, 2).map((name) => "." + CSS.escape(name)).join("")).slice(0, 200);
}
