// What an action asks of a page (docs/design/actions.md): to find its element, to say what
// keeps it from being used, and to ready it. ask is {do, selector, text, on, tab, most, dwell, passed}. The answer has a
// `why` when the element cannot be used, and is `idle` when there is nothing to use.
(ask) => {
	const matching = (root) => {
		const found = [...root.querySelectorAll(ask.selector)];
		for (const e of root.querySelectorAll("*")) if (e.shadowRoot) found.push(...matching(e.shadowRoot));
		return found;
	};
	const above = (e) => e.parentNode ?? e.host;
	const box = (e) => [...e.getClientRects()].find((r) => r.width > 0 && r.height > 0);
	const showing = (found) => found.filter((e) => box(e) && getComputedStyle(e).visibility === "visible");
	// The innermost element at a point of the window, within components too.
	const at = (x, y) => {
		let e = document.elementFromPoint(x, y);
		for (let within; (within = e?.shadowRoot?.elementFromPoint(x, y)) && within !== e; ) e = within;
		return e;
	};
	const tag = (e) => {
		const by = e.id ? ` id="${e.id}"` : e.classList?.length ? ` class="${e.classList}"` : "";
		return `<${e.localName}${by}>`.slice(0, 100);
	};
	// Whether one can write in an element. In a frame one cannot: its fields are another page's.
	const written = (e) => e.isContentEditable || !e.readOnly && (e.localName === "textarea" ||
		e.localName === "input" && !["button", "checkbox", "file", "hidden", "image", "radio", "reset", "submit"].includes(e.type));
	const told = (e) => {
		e.dispatchEvent(new Event("input", {bubbles: true, composed: true}));
		e.dispatchEvent(new Event("change", {bubbles: true}));
	};

	const off = (e) => !!e.closest("button:disabled, input:disabled, select:disabled, textarea:disabled, [aria-disabled=true], [inert]");
	// The name of a tab.
	const called = (e) => {
		const texts = [e.label, e.innerText, e.ariaLabel, e.title, ...[...e.querySelectorAll("[aria-label], [title], [alt]")].map((n) => n.ariaLabel || n.title || n.alt)];
		return [...texts.map((text) => text?.replace(/\s+/g, " ").trim()).find(Boolean) ?? ""].slice(0, 100).join("");
	};

	let e = null, seen = [];
	if (ask.selector) {
		let found;
		try {
			found = matching(document);
		} catch {
			return {why: "the browser does not understand this selector"};
		}
		seen = showing(found);
		e = seen[ask.do === "tab" ? ask.tab - 1 : 0];
		if (!e) return {idle: true, why: found.length ? "the element is hidden" : "no element matches"};
		if (off(e) && (ask.do !== "tabs" || e.localName === "select")) return {idle: true, why: "the element is disabled"};
	}

	switch (ask.do) {
	case "find":
		return {};
	case "tabs": {
		const list = e.localName === "select";
		const tabs = (list ? [...e.options] : seen).map((t, i) => ({n: i + 1, name: called(t) || `${i + 1}`, off: off(t)}));
		return {list, tabs: list ? tabs.filter((_, i) => !e.options[i].matches(":disabled")) : tabs};
	}
	case "option": {
		const o = e.options?.[ask.tab - 1];
		if (!o) return {why: "the option is gone"};
		if (!o.selected) {
			o.selected = true;
			told(e);
		}
		return {};
	}
	case "tab":
		if ([e.ariaSelected, e.ariaChecked, e.ariaPressed].includes("true") || e.ariaCurrent && e.ariaCurrent !== "false") return {set: true};
		// falls through
	case "click": {
		e.scrollIntoView({block: "center", inline: "center", behavior: "instant"});
		const r = box(e);
		const x = r.x + r.width / 2, y = r.y + r.height / 2;
		const hit = at(x, y);
		if (!hit) return {why: "the element lies outside the window"};
		let over = hit;
		while (over && over !== e) over = above(over);
		if (!over && hit.closest("label")?.control !== e) return {why: `the element is covered by ${tag(hit)}`};
		return {x, y};
	}
	case "fill": {
		if (location.origin !== ask.on) return {why: "the page has just gone elsewhere"};
		if (!written(e)) return {why: "the element cannot be written in"};
		if (e.localName === "input" && ["color", "date", "datetime-local", "month", "range", "time", "week"].includes(e.type)) {
			// Their keys depend on the browser's language. The setter is the browser's own: some
			// frameworks replace the element's, and take no note of what is set by that.
			Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set.call(e, ask.text);
			if (e.value !== ask.text) return {why: `the field is for a ${e.type}, and does not take this one`};
			told(e);
			return {set: true};
		}
		e.focus();
		if (!e.getRootNode().activeElement?.contains(e)) return {why: "the element does not take what is typed"};
		if (e.select) e.select(); else getSelection().selectAllChildren(e);
		return {};
	}
	case "type": {
		if (location.origin !== ask.on) return {why: "the page has just gone elsewhere"};
		let field = document.activeElement;
		while (field?.shadowRoot?.activeElement) field = field.shadowRoot.activeElement;
		return field && written(field) ? {} : {why: "something else took the keyboard while it was typed"};
	}
	case "select": {
		if (e.localName !== "select") return {why: "the element is no <select>; a list that a page draws itself is clicked"};
		const options = [...e.options];
		const o = options.find((o) => o.label === ask.text) ?? options.find((o) => o.value === ask.text);
		if (!o) return {why: "the element has no such option"};
		if (o.disabled) return {why: "the option is disabled"};
		if (!o.selected) {
			o.selected = true;
			told(e);
		}
		return {};
	}
	case "pass": return (async () => {
		// From the first of what matches to the end of the last, window by window with what lies
		// between them, and back. It may grow under way, and there may be more of it then.
		const span = () => {
			let n = 0, top = Infinity, bottom = -Infinity;
			for (const part of showing(matching(document))) {
				const r = part.getBoundingClientRect();
				n++;
				top = Math.min(top, r.top + scrollY);
				bottom = Math.max(bottom, r.bottom + scrollY);
			}
			return {top, bottom, size: `${n} in ${Math.round(bottom - top)}`};
		};
		// The page learns what is seen with a frame, and some give up on what is out of sight
		// before they are done.
		const frame = () => new Promise((done) => requestAnimationFrame(done));
		const rested = () => frame().then(frame).then(() => new Promise((done) => requestIdleCallback(done)));
		const from = scrollY, {top, bottom, size} = span();
		if (ask.passed.includes(size) || top >= from && bottom <= from + innerHeight) return {};
		let windows = 0;
		for (let y = top; y < span().bottom; y = scrollY + innerHeight) {
			if (++windows > ask.most) break;
			const before = scrollY;
			scrollTo({top: y, behavior: "instant"});
			if (windows > 1 && scrollY <= before) break; // the page ends here
			await Promise.race([rested(), new Promise((done) => setTimeout(done, ask.dwell))]);
		}
		scrollTo({top: from, behavior: "instant"});
		return {moved: true, windows, size, more: windows > ask.most};
	})();
	case "scroll":
	case "below": {
		// Down by one window, and in what is around an area once that is at its end. "below"
		// says whether there is a way down, and stays.
		const down = (area) => {
			const from = area.scrollTop;
			if (ask.do === "below") return from + area.clientHeight + 1 < area.scrollHeight;
			area.scrollBy({top: area.clientHeight, behavior: "instant"});
			return area.scrollTop > from;
		};
		if (e) return {moved: down(e)};
		const page = document.scrollingElement;
		for (let n = at(innerWidth / 2, innerHeight / 2); n && n !== page; n = above(n)) {
			if (n.clientHeight >= innerHeight / 2 && n.scrollHeight > n.clientHeight && ["auto", "scroll"].includes(getComputedStyle(n).overflowY) && down(n)) return {moved: true};
		}
		return {moved: page !== null && down(page)};
	}
	}
}
