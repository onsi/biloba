if (!window["_biloba"]) {
    let b = {}
    // Biloba runs on real time.  A spec's page clock (clock.js) replaces the page's timers, Date, and
    // performance.now, but biloba.js is installed in every document before clock.js and before the page's
    // own scripts, so these are the browser's.  Anything in here that waits on a timer or a frame, or reads
    // the time, goes through real - never the globals.
    let real = {
        requestAnimationFrame: window.requestAnimationFrame.bind(window),
        setTimeout: window.setTimeout.bind(window),
        clearTimeout: window.clearTimeout.bind(window),
        now: performance.now.bind(performance),
        Date: window.Date,
    }
    let r = (s, guard) => (s === undefined || s === null) ? { success: true } : { success: s, guard: guard }
    let rErr = (err) => { return { error: err } }
    let rRes = (res) => { return { success: true, result: res } }
    // crossInto descends through one open shadow root or same-origin iframe boundary.
    // Closed shadow roots and cross-origin iframes return null (the element won't be found).
    let crossInto = (el) => {
        if (!el) return null
        if (el.shadowRoot) return el.shadowRoot
        try { return el.contentDocument || null } catch (e) { return null }
    }
    // pierceRoot resolves all but the last ">>>" segment to the shadow/iframe root they live
    // in, returning [root, lastSegment] (or [null, ...] if any boundary can't be crossed).
    let pierceRoot = (css) => {
        let segs = css.split(">>>")
        let ctx = document
        for (let i = 0; i < segs.length - 1; i++) {
            let host = ctx.querySelector(segs[i].trim())
            ctx = crossInto(host)
            if (!ctx) return [null, null]
        }
        return [ctx, segs[segs.length - 1].trim()]
    }
    // ---- role / text / label locators (the "a" selector kind) -------------------------------
    // A pragmatic in-page implementation of ARIA role + accessible-name matching (à la
    // getByRole/getByText/getByLabel). It is NOT the full accname spec: it covers explicit
    // role="" + the common implicit roles, and names from aria-labelledby/aria-label/<label>/
    // alt/placeholder/value/text/figcaption/caption/title. It pierces OPEN shadow roots (closed
    // roots and cross-origin frames are skipped, matching crossInto's conservative behavior).
    let normText = (s) => (s || "").replace(/\s+/g, " ").trim()
    // collectElements returns root's element descendants, descending into open shadow roots.
    // root may be a Document, DocumentFragment (shadowRoot), or Element. When root is an Element
    // it is included in the result. Closed shadow roots are skipped.
    let collectElements = (root) => {
        let out = []
        let walk = (node) => {
            let kids = node.querySelectorAll ? node.querySelectorAll("*") : []
            for (let el of kids) {
                out.push(el)
                if (el.shadowRoot) walk(el.shadowRoot)
            }
        }
        if (root.nodeType === 1) { // Element: include it, then walk its (light + shadow) subtree
            out.push(root)
            if (root.shadowRoot) walk(root.shadowRoot)
        }
        walk(root)
        return out
    }
    let implicitRole = (el) => {
        let tag = el.tagName.toLowerCase()
        if (tag === "a" || tag === "area") return el.hasAttribute("href") ? "link" : ""
        if (tag === "h1" || tag === "h2" || tag === "h3" || tag === "h4" || tag === "h5" || tag === "h6") return "heading"
        if (tag === "input") {
            let t = (el.getAttribute("type") || "text").toLowerCase()
            if (t === "checkbox") return "checkbox"
            if (t === "radio") return "radio"
            if (t === "button" || t === "submit" || t === "reset" || t === "image") return "button"
            if (t === "range") return "slider"
            if (t === "search") return "searchbox"
            if (t === "number") return "spinbutton"
            return "textbox" // text, email, tel, url, password, ...
        }
        let map = { button: "button", select: el.multiple ? "listbox" : "combobox", textarea: "textbox", img: el.getAttribute("alt") === "" ? "presentation" : "img", nav: "navigation", main: "main", header: "banner", footer: "contentinfo", aside: "complementary", form: "form", ul: "list", ol: "list", li: "listitem", table: "table", dialog: "dialog", output: "status", progress: "progressbar" }
        return map[tag] || ""
    }
    let roleOf = (el) => {
        let explicit = (el.getAttribute("role") || "").trim().split(/\s+/)[0]
        return explicit || implicitRole(el)
    }
    let accessibleName = (el) => {
        let labelledby = el.getAttribute("aria-labelledby")
        if (labelledby) {
            let names = labelledby.split(/\s+/).map(id => { let r = el.ownerDocument.getElementById(id); return r ? normText(r.textContent) : "" }).filter(Boolean)
            if (names.length) return names.join(" ")
        }
        let aria = el.getAttribute("aria-label")
        if (aria != null && normText(aria)) return normText(aria)
        if (el.labels && el.labels.length) {
            let n = [...el.labels].map(l => normText(l.textContent)).filter(Boolean).join(" ")
            if (n) return n
        }
        let alt = el.getAttribute("alt")
        if (alt != null && normText(alt)) return normText(alt)
        let tag = el.tagName.toLowerCase()
        if (tag === "input" || tag === "textarea" || tag === "select") {
            let t = (el.getAttribute("type") || "").toLowerCase()
            if ((t === "button" || t === "submit" || t === "reset") && el.value) return normText(el.value)
            let ph = el.getAttribute("placeholder")
            if (ph != null && normText(ph)) return normText(ph)
        }
        if (tag === "figure") {
            let cap = el.querySelector("figcaption")
            if (cap && normText(cap.textContent)) return normText(cap.textContent)
        }
        if (tag === "table") {
            let cap = el.querySelector("caption")
            if (cap && normText(cap.textContent)) return normText(cap.textContent)
        }
        let content = normText(el.textContent)
        if (content) return content
        let title = el.getAttribute("title")
        if (title != null && normText(title)) return normText(title)
        return ""
    }
    // describeEl renders an element the way a person would point at it in a failure message:
    // <div#overlay.modal-scrim>.  Classes are capped so a utility-class soup stays one glance wide.
    let describeEl = (el) => {
        if (!el) return ""
        let out = el.tagName.toLowerCase()
        if (el.id) out += "#" + el.id
        let classes = [...el.classList]
        out += classes.slice(0, 3).map(c => "." + c).join("")
        if (classes.length > 3) out += "…"
        return "<" + out + ">"
    }
    let matchText = (actual, target, mode) => mode === "contains" ? actual.includes(target) : actual === target
    let attrText = (el, attr) => { let v = el.getAttribute(attr); return v == null ? null : normText(v) }
    let headingLevel = (el) => {
        let lvl = el.getAttribute("aria-level")
        if (lvl) { let n = parseInt(lvl, 10); if (!isNaN(n)) return n }
        let m = /^h([1-6])$/.exec(el.tagName.toLowerCase())
        return m ? parseInt(m[1], 10) : null
    }
    let stateHolds = (el, state) => {
        if (state === "checked") return el.checked === true || el.getAttribute("aria-checked") === "true"
        if (state === "disabled") return el.disabled === true || el.getAttribute("aria-disabled") === "true"
        if (state === "expanded") return el.getAttribute("aria-expanded") === "true"
        if (state === "pressed") return el.getAttribute("aria-pressed") === "true"
        if (state === "selected") return el.selected === true || el.getAttribute("aria-selected") === "true"
        return false
    }
    // deepParent is a node's parent in the tree ">>>" walks: a shadow root's host, and a same-origin iframe
    // document's <iframe>.  deepContains is Node.contains across both boundaries (composedContains with
    // frame owners), so a scope holds what ">>>" found inside it.
    let deepParent = (node) => node.parentNode || (node.nodeType === 11 ? node.host : node.nodeType === 9 && node.defaultView ? node.defaultView.frameElement : null)
    let deepContains = (scope, el) => {
        for (let node = el; node; node = deepParent(node)) if (node === scope) return true
        return false
    }
    // deepOrder sorts elements from the document, its open shadow roots, and its same-origin iframes into
    // one document order: what is inside a shadow root or an iframe sorts as its host or <iframe> does, just
    // after it, which is the order collectElements walks.
    let deepOrder = (els) => {
        let chains = new Map(els.map(el => {
            let chain = [el]
            for (let up = el; (up = deepParent(up.getRootNode()));) chain.unshift(up)
            return [el, chain]
        }))
        return els.sort((a, b) => {
            let ca = chains.get(a), cb = chains.get(b), i = 0
            while (i < ca.length && i < cb.length && ca[i] === cb[i]) i++
            if (i == ca.length || i == cb.length) return ca.length - cb.length
            let p = ca[i].compareDocumentPosition(cb[i]) // the same tree: the chains agree up to its host
            return p & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : p & Node.DOCUMENT_POSITION_PRECEDING ? 1 : 0
        })
    }
    let locate = (q) => {
        // 1. candidate pool, piercing open shadow roots. `within` scopes to the descendants of the scope
        // element(s), across shadow roots and, for a scope ">>>" reached, inside its iframe; an unresolved
        // scope matches nothing.
        let scopes = q.within ? selEach(q.within) : null
        if (scopes && !scopes.length) return []
        let inScope = (el) => !scopes || scopes.some(s => s !== el && deepContains(s, el))
        let pool = scopes ? scopes.flatMap(collectElements) : collectElements(document)
        if (scopes && scopes.length > 1) pool = deepOrder([...new Set(pool)])
        pool = pool.filter(inScope)
        // 2. base match set. and/or intersect/union what their operands resolved to, wherever ">>>" found it,
        // in document order; the leaf kinds filter the pool by their predicate.
        let matched
        if (q.by === "and" || q.by === "or") {
            let sets = q.operands.map(op => selEach(op))
            let all = sets.map(ns => new Set(ns))
            matched = q.by === "and" ? sets[0].filter(el => all.every(s => s.has(el))) : [...new Set(sets.flat())]
            matched = deepOrder(matched.filter(inScope))
        } else if (q.by === "css") {
            // a ">>>" selector crosses into a shadow root or a same-origin iframe, which Element.matches cannot
            // express: resolve it the way a plain selector would, then narrow what it found like any other leaf
            matched = q.value.includes(">>>") ? selEach("s" + q.value).filter(inScope) : pool.filter(el => el.matches(q.value))
        } else if (q.by === "xpath") {
            let xpathMatches = new Set(selEach("x" + q.value))
            matched = pool.filter(el => xpathMatches.has(el))
        } else if (q.by === "role") {
            matched = pool.filter(el => roleOf(el) === q.role && (!q.nameSet || matchText(accessibleName(el), q.name, q.nameMode)))
        } else if (q.by === "label") {
            matched = pool.filter(el => el.matches("input,select,textarea,button,[contenteditable],[role]") && matchText(accessibleName(el), q.value, q.valueMode))
        } else if (q.by === "text") {
            let m = pool.filter(el => matchText(normText(el.textContent), q.value, q.valueMode))
            matched = m.filter(el => !m.some(other => other !== el && el.contains(other))) // smallest matching element
        } else if (q.by === "placeholder") {
            matched = pool.filter(el => (el.tagName === "INPUT" || el.tagName === "TEXTAREA") && attrText(el, "placeholder") != null && matchText(attrText(el, "placeholder"), q.value, q.valueMode))
        } else if (q.by === "alttext") {
            matched = pool.filter(el => attrText(el, "alt") != null && matchText(attrText(el, "alt"), q.value, q.valueMode))
        } else if (q.by === "title") {
            matched = pool.filter(el => attrText(el, "title") != null && matchText(attrText(el, "title"), q.value, q.valueMode))
        } else if (q.by === "testid") {
            matched = pool.filter(el => el.getAttribute(q.attr || "data-testid") === q.value)
        } else {
            matched = []
        }
        // 3. filters: visible-text, has-descendant, attribute, and visibility (b.isVisible), each optionally negated.
        if (q.filters) for (let f of q.filters) {
            if (f.kind === "containsText") {
                matched = matched.filter(el => matchText(normText(el.textContent), f.value, f.mode) !== f.negate)
            } else if (f.kind === "contains") {
                let targets = selEach(f.selector)
                matched = matched.filter(el => targets.some(t => t !== el && deepContains(el, t)) !== f.negate)
            } else if (f.kind === "hasAttribute") {
                matched = matched.filter(el => (el.hasAttribute(f.name) && (!f.valueSet || el.getAttribute(f.name) === f.value)) !== f.negate)
            } else if (f.kind === "visible") {
                matched = matched.filter(el => b.isVisible(el).success !== f.negate)
            } else if (f.kind === "within") {
                let scopes = selEach(f.selector)
                matched = matched.filter(el => scopes.some(s => s !== el && deepContains(s, el)) !== f.negate)
            }
        }
        // 4. heading level, 5. ARIA states, 6. ordinal.
        if (q.level != null) matched = matched.filter(el => headingLevel(el) === q.level)
        if (q.states) for (let st of q.states) matched = matched.filter(el => stateHolds(el, st))
        if (q.nthSet) {
            let i = q.nth === -1 ? matched.length - 1 : q.nth
            return (i >= 0 && i < matched.length) ? [matched[i]] : []
        }
        return matched
    }

    // refuse throws a refusal: a selector that can never work, whatever the page holds.  The guard around the
    // exported handlers turns it into a fatal response, which Go turns into gomega.StopTrying and the engine
    // into CodeInvalidSelector, so a programmer error stops the poll instead of burning the timeout.
    let refuse = (message) => { throw { refused: message } }
    // refuseArgument is refuse for an argument the element can never take (a ValueLabel on a text input, a
    // string for a checkbox): fatal the same way, but the engine reports it as an invalid argument.
    let refuseArgument = (message) => { throw { refused: message, argument: true } }
    // A locator that names a pseudo-element (Locator.PseudoElement) is not an element: only the computed-style
    // reads can see one, and they take the pseudo apart with splitPseudo before they resolve the host.  The
    // validation pass below refuses it everywhere else before anything resolves; sel/selEach refuse it too, as
    // a backstop for a resolution that did not come through an exported handler.
    let notPseudo = (q) => {
        if (q.pseudo) refuse(`${q.pseudo} is a pseudo-element, which only the computed-style methods can read; this method needs an element`)
        return q
    }
    // A locator marked AllowZeroSize (Locator.AllowZeroSize) asks a box read to report its box even when it has
    // zero width or height.  Only the box reads honour it (see the "box" kind below); the validation pass
    // refuses it everywhere else, naming the locator, so a flag that would be silently ignored is caught.
    let locDesc = (q) => q.by + (q.by == "role" ? "=" + q.role : q.value != null ? "=" + JSON.stringify(q.value) : "")
    let notZeroSize = (q) => {
        if (q.allowZeroSize) refuse(`${locDesc(q)} is an AllowZeroSize locator, which only the box reads (bounding boxes, the pairwise geometry matchers, offsets within a container, in-viewport) accept; this method does not read a box`)
        return q
    }
    // zeroOK reports whether a box read was handed an AllowZeroSize locator for this selector.
    let zeroOK = (s) => typeof s == "string" && s.charAt(0) == "a" && !!JSON.parse(s.slice(1)).allowZeroSize
    // ---- selector validation -----------------------------------------------------------------
    // Every exported handler checks every selector it was handed before it resolves any of them: the one it
    // runs against, the secondary ones (a drag target, a scroll container, the other side of a comparison, a
    // box slot, a mask) and every selector nested in a locator (a Within scope, an And/Or operand, a
    // Containing/NotWithin filter).  So whether a bad selector is refused never depends on whether an earlier
    // one happened to match.  A malformed CSS selector or XPath, an empty one, an attribute filter with no
    // name, and a pseudo-element anywhere but the top of a computed-style read are all refused.
    let cssProbe = document.createDocumentFragment()
    let checkCSS = (css) => {
        if (!css.trim()) refuse("invalid selector: an empty string selects nothing; give a CSS selector or an XPath")
        for (let seg of css.split(">>>")) {
            if (!seg.trim()) refuse(`invalid selector: ${JSON.stringify(css)} has an empty ">>>" segment`)
            try { cssProbe.querySelector(seg) } catch (e) { refuse(`invalid selector: ${e.name}: ${e.message}`) }
        }
    }
    let checkXPath = (xpath) => {
        try { document.createExpression(xpath) } catch (e) { refuse(`invalid selector: ${e.name}: ${e.message}`) }
    }
    let checkSel = (s, argKind) => {
        if (typeof s != "string") return // a node, handed from one handler to another inside biloba.js
        let kind = s.charAt(0), body = s.slice(1)
        if (kind == "s") return checkCSS(body)
        if (kind == "x") return checkXPath(body)
        if (kind != "a") refuse(`invalid selector: ${JSON.stringify(s)}`)
        let q = JSON.parse(body)
        if (argKind != "style") notPseudo(q)
        if (argKind != "box") notZeroSize(q)
        if (q.by == "css") checkCSS(q.value)
        if (q.by == "xpath") checkXPath(q.value)
        if (q.within) checkSel(q.within)
        for (let op of q.operands || []) checkSel(op)
        for (let f of q.filters || []) {
            if (f.kind == "hasAttribute" && !f.name) refuse(`${f.negate ? "NotHavingAttribute" : "HavingAttribute"} requires an attribute name`)
            if (f.selector) checkSel(f.selector)
        }
    }
    // selectorArgs says which of a handler's arguments are selectors, by position: "sel" is a selector,
    // "sels" a list of them, "opts" an options object whose container is one, and "style"/"styles" the same
    // for the computed-style reads, the one place a top-level pseudo-element is allowed, and "box"/"boxes" the
    // same for the box reads, the one place a top-level AllowZeroSize locator is allowed.  A handler not listed
    // takes one selector, first.
    let selectorArgs = {
        fontsReady: [], freezeRendering: [], unfreezeRendering: [], hideCaret: [], showCaret: [], normalizeColor: [], outline: [],
        maskBoxes: ["sels"],
        dragTo: ["sel", "sel"], scrollToStableDragPoints: ["sel", "sel"], offsetWithinP: ["box", "box"], relativeBoxesP: ["box", "box"], documentOrderP: ["sel", "sel"],
        scrollIntoViewP: ["sel", "opts"],
        boundingBoxP: ["box"], inViewportP: ["box"],
        boundingBoxesP: ["box", "boxes"],
        getComputedStyle: ["style"], getComputedStyleP: ["style"], getComputedStyleNumericP: ["style"],
        computedStylesP: ["style", "styles"],
    }
    let checkArgs = (name, args) => (selectorArgs[name] || ["sel"]).forEach((kind, i) => {
        let a = args[i]
        if (kind == "sel" || kind == "style" || kind == "box") checkSel(a, kind)
        else if (kind == "sels" || kind == "styles" || kind == "boxes") (a || []).forEach(s => checkSel(s, { sels: "sel", styles: "style", boxes: "box" }[kind]))
        else if (kind == "opts" && a && a.container) checkSel(a.container)
    })
    // splitPseudo returns [the encoded selector of the host element, the pseudo-element name or undefined].
    let splitPseudo = (s) => {
        if (typeof s != "string" || s.charAt(0) != "a") return [s, undefined]
        let q = JSON.parse(s.slice(1))
        if (!q.pseudo) return [s, undefined]
        let pseudo = q.pseudo
        delete q.pseudo
        return ["a" + JSON.stringify(q), pseudo]
    }
    let sel = (s) => {
        if (typeof s == "string") {
            if (s.charAt(0) == "x") {
                return document.evaluate(s.slice(1), document, null, XPathResult.FIRST_ORDERED_NODE_TYPE, null).singleNodeValue
            }
            if (s.charAt(0) == "a") {
                let ns = locate(notPseudo(JSON.parse(s.slice(1))))
                return ns.length ? ns[0] : null
            }
            let css = s.slice(1)
            if (css.includes(">>>")) {
                let [root, last] = pierceRoot(css)
                return root ? root.querySelector(last) : null
            }
            return document.querySelector(css)
        }
        return s
    }
    let selEach = (s) => {
        if (typeof s == "string") {
            if (s.charAt(0) == "x") {
                let xPathResult = document.evaluate(s.slice(1), document, null, XPathResult.ORDERED_NODE_ITERATOR_TYPE, null)
                const nodes = [];
                for (let node = xPathResult.iterateNext(); node != null; node = xPathResult.iterateNext()) nodes.push(node)
                return nodes
            }
            if (s.charAt(0) == "a") {
                return locate(notPseudo(JSON.parse(s.slice(1))))
            }
            let css = s.slice(1)
            if (css.includes(">>>")) {
                let [root, last] = pierceRoot(css)
                return root ? [...root.querySelectorAll(last)] : []
            }
            return [...document.querySelectorAll(css)]
        }
        return s
    }
    // found rides along on every one()/poll() response: it reports whether the selector resolved on
    // THIS attempt, independent of whether the operation then succeeded.  The Go side folds it into the
    // poll-trajectory recorder so a failure can distinguish "never matched" from "matched, then stopped
    // matching" (the detached-node signature), and HaveProperty's presence-only form branches on it to
    // rebuild the missing-selector error a poll()-based response would otherwise swallow.  Dropping
    // `found` from a poll() handler's response changes which selector-not-found errors surface on the
    // Go side, not just diagnostics.
    let withFound = (result, found) => { result.found = found; return result }
    // ann renders a selector the way a failure message should show it: the "s"/"x"/"a" encoding prefix
    // dropped, introduced by a colon so it reads as a trailing clause.
    let ann = (s) => (typeof s == "string" ? ": " + s.slice(1) : "")
    // notFound is THE missing-element error - the one one() raises - factored out so the hand-rolled
    // multi-selector probes can raise the identical message.  label names WHICH selector went missing
    // when a handler takes more than one ("other "/"container "), so the failure points somewhere.
    let notFound = (s, label) => rErr("could not find DOM element matching " + (label || "") + "selector" + ann(s))
    let one = (...chain) => (s, ...args) => {
        let n = sel(s)
        let errAnnotation = ann(s)
        if (!n) return withFound(notFound(s), false)
        for (let i = 0; i < chain.length - 1; i++) {
            let r = chain[i](n, ...args)
            if (!r.success) return withFound(!!r.error ? r : rErr(r.guard + errAnnotation), true)
        }
        let result = chain[chain.length - 1](n, ...args)
        if (!!result.error) result.error = result.error + errAnnotation
        return withFound(result, true)
    }
    let each = (cb) => (s, ...args) => {
        let ns = selEach(s)
        let errAnnotation = ann(s)

        let result = cb(ns, ...args)
        if (!!result.error) result.error = result.error + errAnnotation
        return result
    }
    // poll is one()'s poll-by-default sibling for the value-extracting getters.  Where one() reports a
    // missing element as an *error* (fail fast), poll reports it as {success:false} with no error so the
    // Go-side matcher RETRIES (Eventually) until the element shows up.  A genuine guard failure or thrown
    // error still surfaces as an error (fail fast).  The final callback may itself return {success:false}
    // (no error) to keep the poll waiting - e.g. a required-but-not-yet-defined property.
    //
    // Reach for poll() only when a MISSING element is genuinely "not ready yet" for the caller.  A handler
    // that backs a MATCHER must use one() instead: Gomega counts an assertion satisfied only when the
    // match result is the desired one AND there is no error, so a silent {success:false} makes
    // ShouldNot(<matcher>) pass instantly against a selector that never matches - a vacuous pass.
    let poll = (...chain) => (s, ...args) => {
        let n = sel(s)
        if (!n) return { success: false, found: false } // not found -> retry, NOT an error
        let errAnnotation = ann(s)
        for (let i = 0; i < chain.length - 1; i++) {
            let r = chain[i](n, ...args)
            if (!r.success) return withFound(!!r.error ? r : rErr(r.guard + errAnnotation), true)
        }
        let result = chain[chain.length - 1](n, ...args)
        if (!!result.error) result.error = result.error + errAnnotation
        return withFound(result, true)
    }
    // parseNameSpec unwraps a property/attribute name argument: a plain string is REQUIRED (it gates the
    // poll until defined) while {__biloba_allow_missing: "x"} (produced by Go's AllowMissing) is optional
    // (returned as null when absent, never blocking the poll).
    let parseNameSpec = (spec) => (spec && typeof spec == "object" && "__biloba_allow_missing" in spec)
        ? { name: spec.__biloba_allow_missing, required: false }
        : { name: spec, required: true }
    let dispatchInputChange = (n) => {
        n.dispatchEvent(new Event('input', { bubbles: true }))
        n.dispatchEvent(new Event('change', { bubbles: true }))
    }
    b.exists = s => r(!!sel(s))
    b.count = each(ns => rRes(ns.length))
    // distinctCountByAttr backs HaveDistinctCount: the number of DISTINCT values the named attribute
    // takes across all matches (elements lacking the attribute collapse into one `null` bucket).  Use
    // it to dedupe transient double-painted nodes keyed by a stable data-* attribute.
    b.distinctCountByAttr = each((ns, attr) => rRes(new Set(ns.map(n => n.getAttribute(attr))).size))
    b.isVisible = one(n => r(n.offsetWidth > 0 || n.offsetHeight > 0 || n.offsetParent != null, "DOM element is not visible"))
    // enabledNode is what "enabled" means for every action: the control is not disabled itself and not
    // disabled by an ancestor (<fieldset disabled>), which only :disabled knows.  Elements :disabled does
    // not apply to fall back to a plain `disabled` property.
    let enabledNode = (n) => !n.disabled && !(n.matches && n.matches(":disabled"))
    b.isEnabled = one(n => r(enabledNode(n), "DOM element is not enabled"))
    // eachIsVisible/eachIsEnabled fail (not vacuously pass) when no elements match: a "every element
    // satisfies" assertion against an empty set is a silent false-positive.  result carries ns.length
    // so the Go matcher can tell "no elements matched" apart from "some element failed the check".
    b.eachIsVisible = each(ns => { return { success: ns.length > 0 && ns.every(n => b.isVisible(n).success), result: ns.length } })
    b.eachIsEnabled = each(ns => { return { success: ns.length > 0 && ns.every(n => b.isEnabled(n).success), result: ns.length } })
    // pointerOpts builds a MouseEvent init from a pointer options object {ox,oy,hasOffset,shift,...}:
    // the coordinates are the element's center, or its top-left corner plus the offset when one is
    // given, and the modifier flags carry through to shift/ctrl/alt/meta-aware handlers.
    let pointerOpts = (n, o) => {
        let rect = n.getBoundingClientRect()
        let cx = o.hasOffset ? rect.left + o.ox : rect.left + rect.width / 2
        let cy = o.hasOffset ? rect.top + o.oy : rect.top + rect.height / 2
        return {
            bubbles: true, cancelable: true, view: window, clientX: cx, clientY: cy,
            shiftKey: !!o.shift, ctrlKey: !!o.control, altKey: !!o.alt, metaKey: !!o.meta,
        }
    }
    // plainPointer is true when no offset or modifier was requested - the case where a plain click
    // can take the maximally-faithful native element.click() path instead of dispatching synthetics.
    let plainPointer = (o) => !o.hasOffset && !o.shift && !o.control && !o.alt && !o.meta
    let dispatchMouse = (n, types, opts) => types.forEach(t => n.dispatchEvent(new MouseEvent(t, opts)))
    // occludedBy runs isClickable's hit-test (shared hitTest/composedContains) WITHOUT gating on it:
    // it returns a description of whatever is topmost at n's center when that thing is neither n nor
    // inside n, and "" otherwise.  A button whose center is covered by its own <span> label is NOT
    // occluded (composedContains sees it).  This is the diagnostic half of the occlusion tradeoff -
    // plain click stays occlusion-blind by design, but a swallowed click now leaves a trail.  One
    // synchronous elementFromPoint inside the click's own atomic snippet; no extra round-trip.
    let occludedBy = (n) => {
        let rect = n.getBoundingClientRect()
        let cx = rect.left + rect.width / 2, cy = rect.top + rect.height / 2
        if (cx < 0 || cy < 0 || cx > window.innerWidth || cy > window.innerHeight) return ""
        let top = hitTest(n.ownerDocument, cx, cy)
        if (!top || composedContains(n, top)) return ""
        return describeEl(top)
    }
    b.click = one(b.isVisible, b.isEnabled, (n, o) => {
        o = o || {}
        let occluder = occludedBy(n) // measured BEFORE dispatch - the click itself may rewrite the DOM
        if (plainPointer(o)) n.click()
        else dispatchMouse(n, ['mousedown', 'mouseup', 'click'], { ...pointerOpts(n, o), button: 0, buttons: 1 })
        return occluder ? rRes(occluder) : r()
    })
    b.dblClick = one(b.isVisible, b.isEnabled, (n, o) => {
        o = o || {}
        if (plainPointer(o)) {
            n.click()
            n.click()
            n.dispatchEvent(new MouseEvent('dblclick', { bubbles: true, cancelable: true, view: window, detail: 2 }))
            return r()
        }
        let opts = { ...pointerOpts(n, o), button: 0, buttons: 1 }
        dispatchMouse(n, ['mousedown', 'mouseup', 'click', 'mousedown', 'mouseup', 'click'], opts)
        n.dispatchEvent(new MouseEvent('dblclick', { ...opts, detail: 2 }))
        return r()
    })
    b.rightClick = one(b.isVisible, b.isEnabled, (n, o) => {
        o = o || {}
        dispatchMouse(n, ['mousedown', 'mouseup', 'contextmenu'], { ...pointerOpts(n, o), button: 2, buttons: 2 })
        return r()
    })
    b.middleClick = one(b.isVisible, b.isEnabled, (n, o) => {
        o = o || {}
        dispatchMouse(n, ['mousedown', 'mouseup', 'auxclick'], { ...pointerOpts(n, o), button: 1, buttons: 4 })
        return r()
    })
    b.tap = one(b.isVisible, b.isEnabled, (n, o) => {
        o = o || {}
        let opts = pointerOpts(n, o), clientX = opts.clientX, clientY = opts.clientY
        let t = new Touch({ identifier: 0, target: n, clientX, clientY })
        n.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true, view: window, pointerType: 'touch', clientX, clientY }))
        n.dispatchEvent(new TouchEvent('touchstart', { bubbles: true, cancelable: true, view: window, touches: [t], targetTouches: [t], changedTouches: [t] }))
        n.dispatchEvent(new PointerEvent('pointerup', { bubbles: true, cancelable: true, view: window, pointerType: 'touch', clientX, clientY }))
        n.dispatchEvent(new TouchEvent('touchend', { bubbles: true, cancelable: true, view: window, touches: [], targetTouches: [], changedTouches: [t] }))
        n.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window, clientX, clientY }))
        return r()
    })
    b.dragTo = one(b.isVisible, (src, targetSel) => {
        let tgt = sel(targetSel)
        // dragTo is a one() handler keyed on the SOURCE selector, so whatever error this callback
        // returns gets the source selector's annotation appended by one() (see one()'s comment above).
        // notFound(targetSel, "target ") supplies the target's own annotation up front, and "; source"
        // primes a label for the one()-appended trailing annotation, so the two selectors read as two
        // distinct, clearly-labeled clauses instead of one selector silently overwriting the other.
        if (!tgt) { let e = notFound(targetSel, "target "); e.error += "; source"; return e }
        let center = (el) => { let b = el.getBoundingClientRect(); return [b.left + b.width / 2, b.top + b.height / 2] }
        let [sx, sy] = center(src), [tx, ty] = center(tgt)
        let fire = (el, type, x, y, buttons) => {
            let opts = { bubbles: true, cancelable: true, view: window, clientX: x, clientY: y, button: 0, buttons: buttons }
            el.dispatchEvent(new PointerEvent('pointer' + type, opts))
            el.dispatchEvent(new MouseEvent('mouse' + type, opts))
        }
        fire(src, 'down', sx, sy, 1)
        let steps = 5
        for (let i = 1; i <= steps; i++) fire(tgt, 'move', sx + (tx - sx) * i / steps, sy + (ty - sy) * i / steps, 1)
        fire(tgt, 'up', tx, ty, 0)
        return r()
    })
    b.scrollWheel = one(b.isVisible, (n, dx, dy) => {
        let box = n.getBoundingClientRect(), x = box.left + box.width / 2, y = box.top + box.height / 2
        let e = new WheelEvent('wheel', { bubbles: true, cancelable: true, view: window, deltaX: dx, deltaY: dy, clientX: x, clientY: y })
        n.dispatchEvent(e)
        if (!e.defaultPrevented) {
            let scrollable = (el) => {
                let s = getComputedStyle(el)
                return (/(auto|scroll)/.test(s.overflowY) && el.scrollHeight > el.clientHeight) || (/(auto|scroll)/.test(s.overflowX) && el.scrollWidth > el.clientWidth)
            }
            let el = n
            while (el && el != document.body && !scrollable(el)) el = el.parentElement
            if (!el || !scrollable(el)) el = document.scrollingElement
            el.scrollTop += dy
            el.scrollLeft += dx
        }
        return r()
    })
    b.focus = one(b.isVisible, b.isEnabled, n => r(n.focus()))
    b.hover = one(b.isVisible, n => {
        let opts = { bubbles: true, cancelable: true, view: window }
        n.dispatchEvent(new PointerEvent('pointerover', opts))
        n.dispatchEvent(new MouseEvent('mouseover', opts))
        n.dispatchEvent(new PointerEvent('pointerenter', opts))
        n.dispatchEvent(new MouseEvent('mouseenter', opts))
        n.dispatchEvent(new MouseEvent('mousemove', opts))
        return r()
    })
    // Every scroll below is instant ({behavior: "instant"}), whatever CSS scroll-behavior the page sets:
    // a smooth scroll would still be animating when the call returned.
    b.scrollIntoView = one(n => { n.scrollIntoView({ block: "start", inline: "nearest", behavior: "instant" }); return r() })
    let alignments = ["start", "center", "end", "nearest"]
    // alignDelta is how far a scroller must move on one axis to put the element's [lo, hi] span at
    // `align` within the scroller's visible [clo, chi] span - scrollIntoView's arithmetic, for one container.
    let alignDelta = (align, lo, hi, clo, chi) => {
        let size = hi - lo, csize = chi - clo
        if (align == "start") return lo - clo
        if (align == "end") return hi - chi
        if (align == "center") return (lo + hi) / 2 - (clo + chi) / 2
        if (lo >= clo && hi <= chi) return 0
        if (lo < clo && hi > chi) return 0
        return ((lo < clo) == (size <= csize)) ? lo - clo : hi - chi
    }
    // scrollIntoViewP backs ScrollIntoView.  With no options it calls the native n.scrollIntoView(), which
    // scrolls every scrollable ancestor; block/inline pass straight through to it.  Given a container
    // (WithinScroller) it scrolls THAT element: to block/inline on both axes when an alignment was asked
    // for, otherwise its top edge (offset CSS pixels below the scroller's top with AtTopOffset - the
    // "under the sticky header" case).  An offset with no container scrolls the nearest scrollable
    // ancestor.  An alignment and an offset together are refused.  No stability wait; that is the
    // deliberate fast-track tradeoff.  Like other actions a missing target is a fast-fail error (one()); a
    // requested-but-absent container reports {success:false} so the poll keeps waiting.
    let scrollIntoViewOne = one((n, opts) => {
        let hasOffset = !!opts.hasOffset, offset = opts.offset || 0
        let aligned = opts.block != null || opts.inline != null
        let block = opts.block || "start", inline = opts.inline || "nearest"
        let scroller
        if (opts.container) {
            scroller = sel(opts.container)
            if (!scroller) return { success: false }
        } else if (!hasOffset) {
            n.scrollIntoView({ block, inline, behavior: "instant" })
            return r()
        } else {
            let scrollable = (el) => { let s = getComputedStyle(el); return /(auto|scroll)/.test(s.overflowY) && el.scrollHeight > el.clientHeight }
            let el = n.parentElement
            while (el && el != document.body && !scrollable(el)) el = el.parentElement
            scroller = (el && scrollable(el)) ? el : document.scrollingElement
        }
        let isRoot = scroller === document.scrollingElement || scroller === document.documentElement || scroller === document.body
        let e = n.getBoundingClientRect()
        if (!aligned) {
            let base = isRoot ? 0 : scroller.getBoundingClientRect().top
            scroller.scrollTo({ top: scroller.scrollTop + (e.top - base) - offset, behavior: "instant" })
            return r()
        }
        let c = scroller.getBoundingClientRect()
        let top = isRoot ? 0 : c.top + scroller.clientTop, left = isRoot ? 0 : c.left + scroller.clientLeft
        let height = isRoot ? document.documentElement.clientHeight : scroller.clientHeight, width = isRoot ? document.documentElement.clientWidth : scroller.clientWidth
        scroller.scrollTo({
            top: scroller.scrollTop + alignDelta(block, e.top, e.bottom, top, top + height),
            left: scroller.scrollLeft + alignDelta(inline, e.left, e.right, left, left + width),
            behavior: "instant",
        })
        return r()
    })
    b.scrollIntoViewP = (s, opts) => {
        opts = opts || {}
        for (let axis of ["block", "inline"]) {
            if (opts[axis] != null && !alignments.includes(opts[axis])) refuseArgument(`${axis} must be one of start, center, end, or nearest, got ${JSON.stringify(opts[axis])}`)
        }
        if ((opts.block != null || opts.inline != null) && opts.hasOffset) refuseArgument("an alignment cannot be combined with a top offset")
        return scrollIntoViewOne(s, opts)
    }
    // scrollToP and scrollByP back ScrollTo/ScrollBy: one instant write to the element's own scroll
    // position, and nothing else - no wait for the scroll event it queues.  An axis given as null is left
    // where it is; a target past the end is clamped to the end (ScrollMax), as the browser clamps it.  The
    // write is the last thing the handler does, so an attempt that writes always succeeds: a poll never
    // writes twice.  "html" is the page (document.scrollingElement in standards mode), as for scrollOffsetP.
    b.scrollToP = one((n, left, top) => {
        let o = { behavior: "instant" }
        if (left != null) o.left = Math.min(left, n.scrollWidth)
        if (top != null) o.top = Math.min(top, n.scrollHeight)
        n.scrollTo(o)
        return r()
    })
    b.scrollByP = one((n, dx, dy) => { n.scrollBy({ left: dx || 0, top: dy || 0, behavior: "instant" }); return r() })
    // dispatchSelection points window.getSelection() at range and fires mouseup on n so
    // selection-driven UIs (floating "highlight → menu" toolbars and the like) react.  selectionchange
    // fires automatically off the getSelection() mutation; the mouseup is the pragmatic touch that
    // wakes the common mouseup-gated menus.
    let dispatchSelection = (n, range) => {
        let selection = window.getSelection()
        selection.removeAllRanges()
        selection.addRange(range)
        n.dispatchEvent(new MouseEvent('mouseup', { bubbles: true, cancelable: true, view: window }))
        return r()
    }
    b.selectText = one(b.isVisible, (n) => {
        let range = document.createRange()
        range.selectNodeContents(n)
        return dispatchSelection(n, range)
    })
    // selectFlatRange maps flat character offsets [start, end) onto the element's text nodes, builds a
    // Range, and dispatches the selection.  shared by selectRange (offsets) and selectOccurrence (substring).
    let selectFlatRange = (n, start, end) => {
        let total = n.textContent.length
        if (start < 0 || end < start || end > total) return rErr(`selection range [${start}, ${end}] is out of bounds (the element's text is ${total} character(s) long)`)
        // walk the element's text nodes, mapping the flat character offsets onto (node, offset) pairs
        let walker = document.createTreeWalker(n, NodeFilter.SHOW_TEXT), pos = 0, sNode = null, sOff = 0, eNode = null, eOff = 0, node
        while (node = walker.nextNode()) {
            let len = node.textContent.length
            if (sNode === null && start <= pos + len) { sNode = node; sOff = start - pos }
            if (eNode === null && end <= pos + len) { eNode = node; eOff = end - pos; break }
            pos += len
        }
        let range = document.createRange()
        if (sNode === null) { range.selectNodeContents(n) } // empty element: [0,0] collapses onto it
        else { range.setStart(sNode, sOff); range.setEnd(eNode, eOff) }
        return dispatchSelection(n, range)
    }
    b.selectRange = one(b.isVisible, (n, start, end) => selectFlatRange(n, start, end))
    b.selectOccurrence = one(b.isVisible, (n, substring, occurrence) => {
        // find the occurrence-th (1-based) appearance of substring in the element's flat textContent,
        // then select exactly that span via the shared flat-offset mapping.
        if (typeof substring != "string" || substring.length == 0) return rErr("substring must be a non-empty string")
        if (typeof occurrence != "number" || occurrence < 1) return rErr("occurrence must be a positive integer")
        let text = n.textContent, start = -1, count = 0, from = 0
        while (true) {
            let idx = text.indexOf(substring, from)
            if (idx < 0) break
            count++
            if (count == occurrence) { start = idx; break }
            from = idx + 1
        }
        if (start < 0) return rErr(`could not find occurrence ${occurrence} of "${substring}" (found ${count} occurrence(s))`)
        return selectFlatRange(n, start, start + substring.length)
    })
    // hitTest pierces open shadow roots: doc.elementFromPoint retargets to the shadow host, so we
    // descend through each host's shadowRoot to find the element actually painted at (x, y). Without
    // this the topmost check below would see the host (not the inner target) and call every element
    // inside an open shadow root obscured.
    let hitTest = (doc, x, y) => {
        let top = doc.elementFromPoint(x, y)
        while (top && top.shadowRoot) {
            let inner = top.shadowRoot.elementFromPoint(x, y)
            if (!inner || inner === top) break
            top = inner
        }
        return top
    }
    // composedContains reports whether `n` is `top` or a flattened-tree ancestor of `top`, walking up
    // across shadow boundaries (Node.contains does not cross them) so the hittability check accepts a
    // target whose painted topmost element lives inside its own shadow tree.
    let composedContains = (n, top) => {
        let node = top
        while (node) {
            if (node === n) return true
            node = node.parentNode || node.host
        }
        return false
    }
    // isClickable is a deterministic, atomic occlusion/hittability check: visible + enabled +
    // the element (or a descendant) is the topmost thing at its own center point. elementFromPoint
    // is synchronous, so this stays in one JS snippet - no async round-trips, no new flakiness.
    // It fails fast (does not wait for animations); that is the deliberate stability tradeoff.
    b.isClickable = one(b.isVisible, b.isEnabled, n => {
        let rect = n.getBoundingClientRect()
        let cx = rect.left + rect.width / 2, cy = rect.top + rect.height / 2
        if (cx < 0 || cy < 0 || cx > window.innerWidth || cy > window.innerHeight) return r(false, "DOM element's center is outside the viewport (it would need to be scrolled into view)")
        let top = hitTest(n.ownerDocument, cx, cy)
        if (!top) return r(false, "DOM element is not hittable at its center point")
        return r(composedContains(n, top), "DOM element is obscured by another element")
    })
    // measurePoint reports an element's centroid (or, given at = {x, y}, the point that far from its
    // top-left corner) in this SESSION'S viewport coordinates, plus whether that point is in the
    // viewport, is hittable (the element/descendant is topmost there), and whether the element is enabled.  It does NOT scroll - callers scroll first.  A tab session that explicitly
    // pierces a same-origin iframe still walks from the element back to the session window, and on each
    // step requires the translated point to land on the frame owner in the parent document, so an
    // overlay over the iframe makes the element not hittable.  A frame
    // session stops at its own window, leaving its one frame-owner translation to the CDP side.
    let measurePoint = (n, at) => {
        let doc = n.ownerDocument, view = doc.defaultView
        let rect = n.getBoundingClientRect()
        // clamp the click point to the part of the element that's inside the viewport, so an element
        // larger than the viewport (whose geometric center is off-screen) is still clicked at a
        // visible point.  For a fully-visible element this is just the element's center.  An explicit
        // offset is taken as given: it is the point the caller asked for, so it is in view or it is not.
        let vx0 = Math.max(rect.left, 0), vy0 = Math.max(rect.top, 0)
        let vx1 = Math.min(rect.right, view.innerWidth), vy1 = Math.min(rect.bottom, view.innerHeight)
        let inLocalViewport = at ? (rect.left + at.x >= 0 && rect.top + at.y >= 0 && rect.left + at.x <= view.innerWidth && rect.top + at.y <= view.innerHeight) : vx1 > vx0 && vy1 > vy0
        let lx = at ? rect.left + at.x : inLocalViewport ? (vx0 + vx1) / 2 : rect.left + rect.width / 2 // local to the element's own document
        let ly = at ? rect.top + at.y : inLocalViewport ? (vy0 + vy1) / 2 : rect.top + rect.height / 2
        let top = inLocalViewport ? hitTest(doc, lx, ly) : null
        let hittable = !!top && composedContains(n, top)
        let cx = lx, cy = ly, translatable = inLocalViewport, frameCover = null, unmappable = false
        try {
            while (view && view !== window && view.frameElement) {
                let fe = view.frameElement
                if (skewsOrRotates(fe)) { unmappable = true; break }
                let fr = fe.getBoundingClientRect()
                // the frame's content is drawn at the owner's rendered size, which a CSS scale changes: map the
                // point through the border and padding, then through the ratio of rendered to layout size
                let cs = fe.ownerDocument.defaultView.getComputedStyle(fe)
                let sx = fe.offsetWidth ? fr.width / fe.offsetWidth : 1, sy = fe.offsetHeight ? fr.height / fe.offsetHeight : 1
                cx = fr.left + (fe.clientLeft + (parseFloat(cs.paddingLeft) || 0) + cx) * sx
                cy = fr.top + (fe.clientTop + (parseFloat(cs.paddingTop) || 0) + cy) * sy
                view = view.parent
                // the point is hittable in the frame's own document, but the parent document may paint
                // something else over the frame there: it must be the frame owner (or inside it) too
                if (hittable) { let over = hitTest(fe.ownerDocument, cx, cy); hittable = !!over && composedContains(fe, over); if (!hittable) frameCover = over }
            }
        } catch (e) { translatable = false } // cross-origin frame: cannot translate
        let inViewport = translatable && cx >= 0 && cy >= 0 && cx <= window.innerWidth && cy <= window.innerHeight
        let enabled = enabledNode(n)
        // reason says why a real click at this point would be refused, in the order the callers check: the
        // facts measured above, put where a failure message can show them.  It is absent for an actionable point.
        let reason = enabled && inViewport && hittable && !unmappable ? "" : !enabled ? "the target is disabled"
            : unmappable ? "the frame is rotated or skewed; realistic clicks can't map points through it"
            : !inViewport ? `the point is outside the viewport (it is at ${coord(cx, cy)}, the viewport is ${window.innerWidth}×${window.innerHeight})`
            : frameCover ? `the point is covered in the embedding document by ${describeHit(frameCover)}`
            : hitReason(n, rect, top, at, lx, ly)
        return { x: cx, y: cy, inViewport: inViewport && !unmappable, hittable: hittable && !unmappable, enabled: enabled, ...(reason && { reason }) }
    }
    // skewsOrRotates reports whether the element, or anything it sits in, is turned, skewed, mirrored or
    // moved through 3D: a transform that is not a scale and a translation cannot be undone by a ratio of sizes.
    let skewsOrRotates = (el) => {
        for (; el; el = el.parentElement) {
            let cs = el.ownerDocument.defaultView.getComputedStyle(el)
            if (cs.rotate && cs.rotate !== "none") return true
            if (!cs.transform || cs.transform === "none") continue
            let m = new DOMMatrix(cs.transform)
            if ([m.b, m.c, m.m13, m.m23, m.m31, m.m32].some(v => Math.abs(v) > 1e-6) || m.a <= 0 || m.d <= 0) return true
        }
        return false
    }
    // hitReason words a hit test that did not land on the target: where it looked, what it found, and the
    // two readings that are easy to mistake for an overlay - an ancestor under the point (a rounded corner,
    // padding, a part of the target that does not hit-test) and a point on the target's very edge (text and
    // inline boxes hit-test against pixel-snapped bounds, so a point a fraction inside can miss).
    let fmt1 = (v) => +v.toFixed(1)
    let coord = (x, y) => `(${fmt1(x)},${fmt1(y)})`
    let hitReason = (n, rect, top, at, lx, ly) => {
        let head = `hit-test ${at ? `at offset (${at.x},${at.y})` : "at its centre"} → viewport ${coord(lx, ly)}`
        let box = `target rect ${fmt1(rect.left)},${fmt1(rect.top)} ${fmt1(rect.width)}×${fmt1(rect.height)}`
        if (!top) return `${head} found no element; ${box}`
        let out = `${head} landed on ${describeHit(top)}, not the target; ${box}`
        if (composedContains(top, n)) out += " (an ancestor of the target, likely a rounded corner, padding or a non-hit-testable part of the target at that point)"
        if (at && Math.min(lx - rect.left, rect.right - lx, ly - rect.top, rect.bottom - ly) <= 1.0001) out += "; text and inline boxes hit-test against pixel-snapped bounds; move the offset inward"
        return out
    }
    // docBox reports an element's rectangle in CSS pixels relative to the TOP-LEVEL document (so x/y
    // already include page scroll).  Like measurePoint it walks the frameElement chain so an element
    // inside a same-origin iframe is translated to top-level page coordinates; the final
    // +scrollX/+scrollY converts the top-level viewport rect into document coordinates.  This is the
    // coordinate space page.CaptureScreenshot clips in, which is why both the element-capture clip and
    // the visual-regression mask rectangles are measured with it.
    let docBox = (n) => {
        let rect = n.getBoundingClientRect()
        let left = rect.left, top = rect.top, view = n.ownerDocument.defaultView
        try {
            while (view && view.frameElement) {
                let fe = view.frameElement, fr = fe.getBoundingClientRect()
                left += fr.left + fe.clientLeft
                top += fr.top + fe.clientTop
                view = view.parent
            }
        } catch (e) { } // cross-origin frame: cannot translate; fall back to local coordinates
        let top0 = view || window
        return { x: left + top0.scrollX, y: top + top0.scrollY, width: rect.width, height: rect.height }
    }
    // describeNode names an element the way a failure message should: the tag, plus whichever of id
    // and class actually narrow it down.  Enough for a reader to find the node in their own markup.
    let describeNode = (n) => {
        let s = n.tagName.toLowerCase()
        if (n.id) s += "#" + n.id
        let cls = (n.getAttribute("class") || "").trim()
        if (cls) s += "." + cls.split(/\s+/).slice(0, 3).join(".")
        return s
    }
    // describeHit is describeNode plus the data-testid, the attribute test suites point at elements with.
    let describeHit = (n) => { let id = n.getAttribute("data-testid"); return describeNode(n) + (id ? `[data-testid="${id}"]` : "") }
    // clipperOf finds the ancestor that is CLIPPING an element out of its own capture, and reports how
    // much of the element survives that clip.  This exists because a screenshot can only contain what
    // the browser painted: captureBeyondViewport expands the MAIN FRAME's viewport, so an element
    // below the document fold captures fine, but an element scrolled outside an inner overflow:auto
    // pane was never painted and comes back as a flat rectangle of the pane's background.  A blank
    // capture is stable, so as a baseline it passes forever while comparing nothing.
    //
    // The walk deliberately skips <html>/<body>: the document scroller is the case
    // captureBeyondViewport already handles, and flagging it would fire on every ordinary
    // below-the-fold capture.
    let clipperOf = (n) => {
        let rect = n.getBoundingClientRect()
        let area = rect.width * rect.height
        if (area <= 0) return null
        let el = n.parentElement
        while (el && el !== document.body && el !== document.documentElement) {
            let s = getComputedStyle(el)
            if (/(auto|scroll|hidden|clip)/.test(s.overflowX) || /(auto|scroll|hidden|clip)/.test(s.overflowY)) {
                let r = el.getBoundingClientRect()
                let w = Math.max(0, Math.min(rect.right, r.right) - Math.max(rect.left, r.left))
                let h = Math.max(0, Math.min(rect.bottom, r.bottom) - Math.max(rect.top, r.top))
                let visible = (w * h) / area
                // 0.999 rather than 1: a fractional layout can leave a sub-pixel sliver outside the
                // clip on a box that is, for every purpose anybody cares about, fully visible.
                if (visible < 0.999) return { clipper: describeNode(el), visibleFraction: visible }
            }
            el = el.parentElement
        }
        return null
    }
    // fullyInViewport reports whether an element's box lies entirely within the TOP-LEVEL visual
    // viewport.  This is what decides whether a capture needs Chrome's captureBeyondViewport, which is
    // not free: it drives the layout viewport down and back, and a responsive page OBSERVES that -
    // matchMedia flips, a resize fires, and an app that re-renders on its breakpoint can unmount the
    // very subject being captured.  A subject already in view needs none of it.
    //
    // Conservative on every uncertainty: a cross-origin frame we cannot translate through reports
    // false, which keeps the old always-expand behaviour for the case we cannot reason about.
    let fullyInViewport = (n) => {
        let rect = n.getBoundingClientRect()
        let left = rect.left, top = rect.top, view = n.ownerDocument.defaultView
        try {
            while (view && view.frameElement) {
                let fe = view.frameElement, fr = fe.getBoundingClientRect()
                left += fr.left + fe.clientLeft
                top += fr.top + fe.clientTop
                view = view.parent
            }
            let top0 = view || window
            return left >= 0 && top >= 0 && left + rect.width <= top0.innerWidth && top + rect.height <= top0.innerHeight
        } catch (e) { return false } // cross-origin frame: cannot translate, so assume it is not
    }
    // boundingBox reports the first matching element's clip rectangle for page.CaptureScreenshot,
    // along with the clipping ancestor (if any) that would leave part of that rectangle unpainted and
    // whether the element is already fully in view.  Errors on a zero-area element.
    b.boundingBox = one(n => {
        let box = docBox(n)
        if (box.width <= 0 || box.height <= 0) return rErr("DOM element has zero area")
        let clipped = clipperOf(n)
        if (clipped) { box.clipper = clipped.clipper; box.visibleFraction = clipped.visibleFraction }
        box.inViewport = fullyInViewport(n)
        return rRes(box)
    })
    // fontsReady resolves once the document's web fonts have finished loading.  A capture taken before
    // a font swap lands measures text in the fallback face - which the ASSERT path rides out by
    // re-capturing every poll attempt, but a baseline WRITE cannot, since it passes on the first
    // attempt it settles on.  Async (returns a Promise); invoked with awaitPromise on the Go side.
    b.fontsReady = () => {
        if (!document.fonts || !document.fonts.ready) return Promise.resolve(r())
        return document.fonts.ready.then(() => r(), () => r())
    }
    // maskBoxes reports EVERY element matching ANY of the given selectors, in the same top-level
    // document coordinates boundingBox produces, so Go can paint those regions out of a capture before
    // comparing it against a baseline.  It takes the whole list rather than one selector at a time so
    // b.Mask(a, b, c) measures all three in ONE atomic read of the page - a capture happens on every
    // poll attempt, and three round trips could each see a different frame.  A selector that matches
    // nothing contributes nothing rather than erroring - masking an element that is only sometimes on
    // the page must not fail the assertion - and zero-area elements are dropped since there is nothing
    // to paint over.
    b.maskBoxes = (ss) => rRes(ss.flatMap(s => selEach(s)).map(docBox).filter(x => x.width > 0 && x.height > 0))
    // freezeRendering pins the page in its deterministic un-animated state for a visual capture: CSS
    // animations and transitions off, the blinking text caret invisible, smooth scrolling off.  It is
    // `animation: none` rather than `animation-play-state: paused` on purpose - pausing freezes each
    // animation at whatever frame it happened to reach, which is the nondeterminism we are trying to
    // remove, while none resets to the un-animated rendering.  The stylesheet goes into every OPEN
    // shadow root as well as the document: a `*` rule in a document stylesheet does not apply inside a
    // shadow root, so without this a web component would keep animating - and keep blinking its caret -
    // right through the capture.  Closed shadow roots cannot be reached and are left alone by design.
    // Idempotent, as is unfreezeRendering.
    //
    // A CSS animation on a scroll or view timeline (animation-timeline: scroll()/view()) is left running:
    // it depends only on the scroll position, so it is already deterministic, and `animation: none` would
    // render a scrolled page as if it were at the top.  CSS cannot select an element by its animation's
    // timeline, so the freeze marks those elements with an attribute and exempts the marked ones.
    let scrollDrivenAttr = "data-biloba-scroll-driven"
    let freezeCSS = "*, *::before, *::after { transition: none !important; caret-color: transparent !important; scroll-behavior: auto !important; } " +
        `:not([${scrollDrivenAttr}]), :not([${scrollDrivenAttr}])::before, :not([${scrollDrivenAttr}])::after { animation: none !important; }`
    let markScrollDriven = () => {
        if (!document.getAnimations || typeof CSSAnimation === "undefined") return
        for (let a of document.getAnimations()) {
            let target = a.effect && a.effect.target
            if (target && a instanceof CSSAnimation && a.timeline && !(a.timeline instanceof DocumentTimeline)) target.setAttribute(scrollDrivenAttr, "")
        }
    }
    // freezeRoots is the document plus every open shadow root under it (collectElements already
    // descends open roots, so nested components are included).  ShadowRoot inherits getElementById from
    // DocumentFragment, so the idempotence check below reads the same on either kind of root; only the
    // append target differs.
    let freezeRoots = () => [document, ...collectElements(document).filter(el => el.shadowRoot).map(el => el.shadowRoot)]
    b.freezeRendering = () => {
        markScrollDriven()
        for (let root of freezeRoots()) {
            if (root.getElementById("_biloba-freeze")) continue
            let s = document.createElement("style")
            s.id = "_biloba-freeze"
            s.textContent = freezeCSS
            let host = (root === document) ? document.head : root
            host.appendChild(s)
        }
        return rRes(true)
    }
    b.unfreezeRendering = () => {
        for (let root of freezeRoots()) {
            let s = root.getElementById("_biloba-freeze")
            if (s) s.remove()
            for (let el of root.querySelectorAll(`[${scrollDrivenAttr}]`)) el.removeAttribute(scrollDrivenAttr)
        }
        return rRes(true)
    }
    // hideCaret/showCaret back the HideCaret capture option: the caret half of the freeze on its own, for
    // a capture that should keep its animations.  Same roots, same idempotence.
    let caretCSS = "*, *::before, *::after { caret-color: transparent !important; }"
    b.hideCaret = () => {
        for (let root of freezeRoots()) {
            if (root.getElementById("_biloba-caret")) continue
            let s = document.createElement("style")
            s.id = "_biloba-caret"
            s.textContent = caretCSS
            let host = (root === document) ? document.head : root
            host.appendChild(s)
        }
        return rRes(true)
    }
    b.showCaret = () => {
        for (let root of freezeRoots()) {
            let s = root.getElementById("_biloba-caret")
            if (s) s.remove()
        }
        return rRes(true)
    }
    // whenStable resolves once EVERY node's box has stopped moving - two consecutive animation frames
    // with the same rects, bounded so a perpetually-animating element can't hang.  Realistic input has
    // to land where the element will still be when the event arrives, so every scroll below waits here
    // before anything is measured.
    let whenStable = (ns) => new Promise(resolve => {
        let key = () => ns.map(n => { let r = n.getBoundingClientRect(); return [r.left, r.top, r.width, r.height].join(",") }).join("|")
        let prev = null, frames = 0
        let check = () => {
            let k = key()
            if (k === prev || frames++ > 30) resolve()
            else { prev = k; real.requestAnimationFrame(check) }
        }
        real.requestAnimationFrame(check)
    })
    // centerIn scrolls an element to the middle of every scrollable ancestor and of the viewport.
    let centerIn = (n) => n.scrollIntoView({ block: "center", inline: "center" })
    // bringIntoView is centerIn for a single realistic interaction, but it leaves alone an element that
    // is already entirely on screen (in the viewport, cut off by no ancestor) and topmost at its center:
    // scrolling that one would only move the page under the user for nothing, and would re-frame a
    // spec's later screenshots.  Anything less than that - partly off screen, clipped by a pane, under
    // a sticky header - is centered, which is what clears those.
    let bringIntoView = (n) => {
        if (fullyInViewport(n) && !clipperOf(n) && measurePoint(n).hittable) return
        centerIn(n)
    }
    // scrollableAncestors lists the INNER ancestors that can actually scroll n, nearest first.  Only
    // ones with somewhere to scroll count: an overflow:auto box whose content fits cannot move
    // anything, and treating it as the scroller a pair shares would frame them by scrolling nothing.
    // <html>/<body> are left out the way clipperOf leaves them out - the document scroller is reached
    // through window, which is where callers fall back when a pair shares no inner scroller.
    let scrollableAncestors = (n) => {
        let out = []
        for (let el = n.parentElement; el && el !== document.body && el !== document.documentElement; el = el.parentElement) {
            let s = getComputedStyle(el)
            let scrolls = /auto|scroll|overlay/.test(s.overflowY) || /auto|scroll|overlay/.test(s.overflowX)
            if (scrolls && (el.scrollHeight > el.clientHeight || el.scrollWidth > el.clientWidth)) out.push(el)
        }
        return out
    }
    // frameBoth scrolls to ONE position that shows two elements at once: it brings the pair's
    // neighbourhood into view off the first, then shifts whichever scroller they share so their
    // midpoint - rather than either endpoint - sits at that scroller's center.  Two rows of the same
    // list can be centered individually and still never share a frame; their midpoint can.
    let frameBoth = (a, z) => {
        centerIn(a)
        let ofZ = scrollableAncestors(z)
        let common = scrollableAncestors(a).find(el => ofZ.includes(el))
        let ra = a.getBoundingClientRect(), rz = z.getBoundingClientRect()
        let midX = (ra.left + ra.width / 2 + rz.left + rz.width / 2) / 2
        let midY = (ra.top + ra.height / 2 + rz.top + rz.height / 2) / 2
        if (common) {
            let rc = common.getBoundingClientRect()
            common.scrollBy(midX - (rc.left + rc.width / 2), midY - (rc.top + rc.height / 2))
        } else {
            window.scrollBy(midX - window.innerWidth / 2, midY - window.innerHeight / 2)
        }
    }
    // scrollToStablePoint backs single-element realistic interactions: it scrolls the element to the
    // viewport center unless it is already on screen and clickable (bringIntoView), waits for its box to
    // stop moving, then returns measurePoint.  Async (returns a
    // Promise); invoked with awaitPromise on the Go side.
    b.scrollToStablePoint = (s) => {
        let n = sel(s)
        if (!n) return Promise.resolve(notFound(s))
        if (!b.isVisible(n).success) return Promise.resolve(rErr("DOM element is not visible" + ann(s)))
        bringIntoView(n)
        return whenStable([n]).then(() => rRes(measurePoint(n)))
    }
    // scrollToStableDragPoints measures BOTH endpoints of a realistic drag at a single scroll position.
    // Measuring them one at a time is the failure it exists to prevent: scrolling the target into view
    // moves the source, so the coordinate already recorded for the source names whatever slid into that
    // spot.  For two rows of one scrolling list the two coordinates land on top of each other, and the
    // press and release then arrive together, so the page receives a click on the target from a spec
    // that asked for a drag.
    //
    // So it walks candidate scroll positions and measures both points together after each, taking the
    // first position where both are actionable: as they already are (the common case, and it disturbs
    // nothing), then the pair framed around their midpoint, then each endpoint scrolled into view with
    // the other scrolled second, which is what endpoints in separate scrollers need.  ok:false means no
    // candidate showed both, and the Go side reports that instead of dragging with coordinates it knows
    // are stale.  Async (returns a Promise); invoked with awaitPromise on the Go side.
    b.scrollToStableDragPoints = (srcSel, tgtSel) => {
        let src = sel(srcSel), tgt = sel(tgtSel)
        if (!src) return Promise.resolve(notFound(srcSel, "source "))
        if (!tgt) return Promise.resolve(notFound(tgtSel, "target "))
        if (!b.isVisible(src).success) return Promise.resolve(rErr("source DOM element is not visible" + ann(srcSel)))
        if (!b.isVisible(tgt).success) return Promise.resolve(rErr("target DOM element is not visible" + ann(tgtSel)))
        let candidates = [
            () => { },
            () => frameBoth(src, tgt),
            () => { centerIn(tgt); centerIn(src) },
            () => { centerIn(src); centerIn(tgt) },
        ]
        let actionable = (p) => p.enabled && p.inViewport && p.hittable
        let attempt = (i) => {
            candidates[i]()
            return whenStable([src, tgt]).then(() => {
                let s = measurePoint(src), t = measurePoint(tgt)
                if (actionable(s) && actionable(t)) return rRes({ source: s, target: t, ok: true })
                if (i + 1 < candidates.length) return attempt(i + 1)
                // Nothing framed both, so name why.  An endpoint sitting outside its own scroller's
                // band reads as "something else is on top of it" through a hit test, which points at
                // the wrong problem - clipperOf names the pane instead, and that is the geometry that
                // brings a drag here in the first place.
                let clippedOut = (n) => { let c = clipperOf(n); return (c && c.visibleFraction <= 0) ? c.clipper : "" }
                return rRes({ source: s, target: t, ok: false, sourceClipper: clippedOut(src), targetClipper: clippedOut(tgt) })
            })
        }
        return attempt(0)
    }
    // measureCorner reports an element's top-left corner in this session's viewport coordinates, plus
    // whether the element is enabled.  Like measurePoint it walks only as far as the session window.
    // Callers add their own (offsetX, offsetY) and check the resulting point against the viewport.
    let measureCorner = (n) => {
        let rect = n.getBoundingClientRect()
        let left = rect.left, top = rect.top, view = n.ownerDocument.defaultView, translatable = true
        try {
            while (view && view !== window && view.frameElement) {
                let fe = view.frameElement, fr = fe.getBoundingClientRect()
                left += fr.left + fe.clientLeft
                top += fr.top + fe.clientTop
                view = view.parent
            }
        } catch (e) { translatable = false } // cross-origin frame: cannot translate
        return { left: left, top: top, translatable: translatable, enabled: enabledNode(n), innerWidth: window.innerWidth, innerHeight: window.innerHeight }
    }
    // scrollToStableOffsetPoint backs a realistic pointer interaction with b.At: it brings the element into
    // view the way scrollToStablePoint does, waits for its box to stop moving, then returns measurePoint
    // of the point (ox, oy) from its top-left corner - so the enabled, in-viewport and hittable answers
    // describe the point the click will land on, through every parent frame, not the element's center.
    // One element, one scroll, so it has nothing of scrollToStableDragPoints' two-endpoint problem.
    // Async (returns a Promise).
    b.scrollToStableOffsetPoint = (s, ox, oy) => {
        let n = sel(s)
        if (!n) return Promise.resolve(notFound(s))
        if (!b.isVisible(n).success) return Promise.resolve(rErr("DOM element is not visible" + ann(s)))
        bringIntoView(n)
        return whenStable([n]).then(() => rRes(measurePoint(n, { x: ox, y: oy })))
    }
    // measurePointNow is measurePoint where the element is, with no scroll and no wait.  A realistic click
    // measures it again after the pointer has moved onto it: moving runs the page's own handlers, which
    // can move or cover or replace the target, and a second scroll would only hide that.  An offset
    // (ox, oy) is measured the way scrollToStableOffsetPoint measures it.
    b.measurePointNow = one(b.isVisible, (n, ox, oy) => rRes(measurePoint(n, ox == null ? undefined : { x: ox, y: oy })))
    // scrollToAndPointAt backs realistic ClickEach: scroll+measure the index-th match (no stability
    // wait), or null when it is missing/hidden so the caller can skip it.  With settle it only measures, as
    // measurePointNow does, for the look after the pointer has moved.
    b.scrollToAndPointAt = each((ns, i, settle) => {
        let n = ns[i]
        if (!n || !b.isVisible(n).success) return rRes(null)
        if (!settle) bringIntoView(n)
        return rRes(measurePoint(n))
    })
    // pointerTarget backs Pointer.MoveToElement: the element's center, or (o.ox, o.oy) from its top-left
    // corner, in this session's viewport, read where the element is now - no scroll, no stability wait,
    // since the caller owns the timeline.  A point outside the viewport is an error rather than a move
    // the page could never receive.
    b.pointerTarget = one(b.isVisible, (n, o) => {
        let c = measureCorner(n), rect = n.getBoundingClientRect()
        if (!c.translatable) return rErr("cannot locate the DOM element through a cross-origin frame")
        let x = c.left + (o.hasOffset ? o.ox : rect.width / 2), y = c.top + (o.hasOffset ? o.oy : rect.height / 2)
        if (x < 0 || y < 0 || x > c.innerWidth || y > c.innerHeight) return rErr("the point (" + x + ", " + y + ") is outside the " + c.innerWidth + "x" + c.innerHeight + " viewport, and the pointer does not scroll - scroll the element into view first")
        return rRes({ x: x, y: y })
    })
    // inputKind classifies a form control so the realistic track can decide how to drive it.
    b.inputKind = one(n => {
        let t = n.type
        if (t === "checkbox") return rRes("checkbox")
        if (t === "radio") return rRes("radio")
        if (t === "select-one" || t === "select-multiple") return rRes("select")
        return rRes("text")
    })
    b.blur = one(n => r(n.blur()))
    // focusedElement is the document's focused element, or null when nothing is: no focus at all, or the
    // <body> the browser reports for "nothing in particular".  A focused <iframe> is an element like any other.
    let focusedElement = () => { let a = document.activeElement; return a && a !== document.body ? a : null }
    // blurFocused backs BlurFocused: blur whatever holds focus in this document (a no-op when nothing does).
    // It never reaches into an <iframe> that holds focus; it blurs the <iframe> element itself.
    b.blurFocused = () => { let a = focusedElement(); if (a && a.blur) a.blur(); return r() }
    // describeFocused backs HaveNothingFocused: the focused element's description, "" when nothing holds focus.
    b.describeFocused = () => { let a = focusedElement(); return rRes(a ? describeEl(a) : "") }
    b.node = (s) => sel(s)
    // validate backs the clients' checks of a selector they are about to hand something other than a handler
    // (the node an upload sets files on, a frame query's element): the validation pass is the whole of it.
    b.validate = () => r()
    b.clickEach = each(ns => {
        ns.forEach(n => b.click(n))
        return r()
    })
    // radioGroup lists the radios in n's group the way the browser defines one: the radios of n's own tree
    // (its document, shadow root or frame document) with n's name and n's form owner, both null counting
    // as the same.  An unnamed radio is a group of one.  Names and values are compared as properties,
    // never put into a selector, so quotes and backslashes in them are just characters.
    let radioGroup = (n) => n.name === "" ? [n] : [...n.getRootNode().querySelectorAll("input[type=radio]")].filter(o => o.name === n.name && o.form === n.form)
    let getValueImpl = (n) => {
        if (n.type == "checkbox") {
            return rRes(n.checked)
        } else if (n.type == "radio") {
            let selected = radioGroup(n).find(o => o.checked)
            if (!!selected) return rRes(selected.value)
            return rRes(null)
        } else if (n.type == "select-multiple") {
            // multiple marks the one array the Go client converts to a []string; any other value (a custom
            // element's array included) is handed back as the page produced it
            return { success: true, result: [...n.selectedOptions].map(o => o.value), multiple: true }
        }
        return rRes(n.value)
    }
    b.getValue = one(getValueImpl)
    b.getValueP = poll(getValueImpl) // GetValue: poll until the element is present ("" is a valid value)
    // getValueForEach backs CurrentValueForEach: a pure snapshot of each match's rationalized value.
    // multipleEach lists which matches are a <select multiple> (their entries are the selected option values).
    b.getValueForEach = each((ns) => ({ success: true, result: ns.map(n => getValueImpl(n).result), multipleEach: ns.map(n => n.type == "select-multiple") }))
    // optionLabel is what ValueLabel matches on (setValue) and what getValueLabel reads back: the option's
    // label, which is the label attribute when the option has one and its whitespace-normalized text
    // otherwise (option.label) - what the browser shows in the dropdown.
    let optionLabel = (o) => o.label
    let getValueLabelImpl = (n) => {
        if (n.type == "select-multiple") return rRes([...n.selectedOptions].map(optionLabel))
        if (n.type == "select-one") return rRes(n.selectedOptions.length ? optionLabel(n.selectedOptions[0]) : "")
        return rErr(`a value label is only defined for <select> elements, but this is ${n.tagName == "INPUT" ? `an <input type="${n.type}">` : `a <${n.tagName.toLowerCase()}>`}`)
    }
    b.getValueLabel = one(getValueLabelImpl)
    b.getValueLabelP = poll(getValueLabelImpl) // GetValueLabel: poll until the element is present ("" is a valid label)
    b.getValueLabelForEach = each((ns) => {
        let labels = []
        for (let n of ns) {
            let res = getValueLabelImpl(n)
            if (res.error) return res
            labels.push(res.result)
        }
        return rRes(labels)
    })
    // radioFor resolves the radio in n's group whose value is v (n is any radio of the group), or the
    // error setValue reports for a value that is not a string, not in the group, hidden or disabled.
    let radioFor = (n, v) => {
        if (typeof v != "string") return rErr("Radio inputs only accept string values")
        let o = radioGroup(n).find(o => o.value === v)
        if (!o) return rErr(`Radio input does not have option with value "${v}"`)
        if (!b.isVisible(o).success) return rErr(`The "${v}" option is not visible`)
        if (!b.isEnabled(o).success) return rErr(`The "${v}" option is not enabled`)
        return rRes(o)
    }
    // scrollToStableRadioPoint backs realistic SetValue on a radio group and is the one place that decides
    // what the real click does.  It resolves the radio holding value v in s's group (with setValue's errors
    // for a value the group does not offer), scrolls it into view like scrollToStablePoint, and once its box
    // has stopped moving resolves the group again and rechecks, so the answer describes the page as it is
    // when the click is sent: {checked: true} when the radio is already selected (nothing to click), an
    // error the caller retries when the target went away or was replaced, or measurePoint of the radio
    // (so the click lands on it, and is refused when something covers it) with checked: false.  Async.
    b.scrollToStableRadioPoint = (s, v, settle) => {
        let resolve = () => {
            let n = sel(s)
            if (!n) return notFound(s)
            // the page can change what the subject is while we wait: a radio today, something else later
            if (n.type !== "radio") return rErr("the DOM element is no longer a radio input" + ann(s))
            for (let check of [b.isVisible, b.isEnabled]) {
                let c = check(n)
                if (!c.success) return rErr(c.guard + ann(s))
            }
            let t = radioFor(n, v)
            return t.error ? rErr(t.error + ann(s)) : t
        }
        let t = resolve()
        if (t.error) return Promise.resolve(t)
        if (t.result.checked) return Promise.resolve(rRes({ checked: true }))
        // settle is the look after the pointer has moved onto the radio, which can have run the page's handlers:
        // decide again where things are now, without scrolling or waiting
        if (settle) return Promise.resolve(rRes({ ...measurePoint(t.result), checked: false }))
        bringIntoView(t.result)
        return whenStable([t.result]).then(() => {
            let u = resolve()
            if (u.error) return u
            if (u.result.checked) return rRes({ checked: true })
            if (u.result !== t.result) return rErr("the radio was replaced while scrolling it into view" + ann(s))
            return rRes({ ...measurePoint(u.result), checked: false })
        })
    }
    // scrollToStableCheckboxPoint backs realistic SetValue on a checkbox, the way scrollToStableRadioPoint
    // does for a radio: the one place that decides whether a real click is still needed.  It scrolls the
    // checkbox into view, and once its box has stopped moving resolves it again and rechecks, so the answer
    // describes the page as it is when the click is sent: {satisfied: true} when the checkbox is already in
    // the desired state (nothing to click - a click now would toggle it back), an error the caller retries
    // when the subject stopped being a checkbox, went away or was replaced, or measurePoint of the checkbox
    // (so the click lands on it, and is refused when something covers it).  Async.
    b.scrollToStableCheckboxPoint = (s, desired, settle) => {
        let resolve = () => {
            let n = sel(s)
            if (!n) return notFound(s)
            if (n.type !== "checkbox") return rErr("the DOM element is no longer a checkbox input" + ann(s))
            for (let check of [b.isVisible, b.isEnabled]) {
                let c = check(n)
                if (!c.success) return rErr(c.guard + ann(s))
            }
            return rRes(n)
        }
        let t = resolve()
        if (t.error) return Promise.resolve(t)
        if (t.result.checked === desired) return Promise.resolve(rRes({ satisfied: true }))
        if (settle) return Promise.resolve(rRes(measurePoint(t.result))) // the look after the pointer moved, as for a radio
        bringIntoView(t.result)
        return whenStable([t.result]).then(() => {
            let u = resolve()
            if (u.error) return u
            if (u.result.checked === desired) return rRes({ satisfied: true })
            if (u.result !== t.result) return rErr("the checkbox was replaced while scrolling it into view" + ann(s))
            return rRes(measurePoint(u.result))
        })
    }
    // a ValueLabel argument arrives as {__biloba_value_label: "..."}; labelOf unwraps it (or returns null)
    let labelOf = (val) => (val && typeof val == "object" && "__biloba_value_label" in val) ? val.__biloba_value_label : null
    let setValueOn = one(b.isVisible, b.isEnabled, (n, v) => {
        if (n.type == "select-one") {
            let label = labelOf(v)
            if (label !== null) {
                let o = [...n.options].find(o => optionLabel(o) == label)
                if (!o) return rErr(`Select input does not have option with label "${label}"`)
                n.focus()
                // a label names one option: select that option, not the first one that shares its value
                n.selectedIndex = o.index
                n.blur()
            } else {
                // compare .value (the option's value attribute, or its text when it has none: what the getter
                // reads) and select by index, so a quote in the value is just a character
                let o = [...n.options].find(o => o.value == v)
                if (!o) return rErr(`Select input does not have option with value "${v}"`)
                n.focus()
                n.selectedIndex = o.index
                n.blur()
            }
        } else if (n.type == "checkbox") {
            n.focus()
            n.checked = v
            n.blur()
        } else if (n.type == "radio") {
            let t = radioFor(n, v)
            if (t.error) return t
            let o = t.result
            o.focus()
            o.checked = true
            o.blur()
            n = o
        } else if (n.type == "select-multiple") {
            if (!Array.isArray(v)) return rErr("Multi-select inputs only accept []string values")
            let options = [...n.options]
            let optionsToSelect = []
            for (value of v) {
                let label = labelOf(value)
                let o = label !== null ? options.find(o => optionLabel(o) == label) : options.find(o => o.value == value)
                if (!o) return rErr(`The "${label !== null ? label : value}" option does not exist`)
                if (!b.isEnabled(o).success) return rErr(`The "${label !== null ? label : value}" option is not enabled`)
                optionsToSelect.push(o)
            }
            options.forEach(o => o.selected = false)
            optionsToSelect.forEach(o => o.selected = true)
        } else {
            // set via the native prototype value setter so React/Vue/Solid *controlled* inputs update.
            // these frameworks install a value tracker that shadows the element's own value setter and
            // gates onChange on it; a raw `n.value = v` updates the tracker's cache too, so the dispatched
            // input event looks like a no-op and the framework reconciles the DOM back to its bound state.
            // calling the original prototype setter bypasses the tracker so the change is seen as genuine.
            // we deliberately do NOT blur() here: input+change are dispatched explicitly below, so blurring
            // adds no event semantics for text inputs and would fire onBlur handlers (commit-on-blur, inline
            // edit unmount, ...) as a surprising side effect mid-call.
            n.focus()
            let proto = n instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype
            Object.getOwnPropertyDescriptor(proto, 'value').set.call(n, v)
        }
        n.dispatchEvent(new Event('input', { bubbles: true }))
        n.dispatchEvent(new Event('change', { bubbles: true }))
        return r()
    })
    // a value the element can never take is the caller's mistake, so it is refused at once (fatal: a poll
    // stops on it) rather than after waiting for the element to become visible and enabled
    b.setValue = (s, v) => {
        let n = sel(s)
        if (n && labelOf(v) !== null && n.type != "select-one") refuseArgument("ValueLabel is only supported for <select> elements" + ann(s))
        if (n && n.type == "checkbox" && typeof v != "boolean") refuseArgument("Checkboxes only accept boolean values" + ann(s))
        return setValueOn(s, v)
    }
    b.getAttribute = one((n, a) => rRes(n.getAttribute(a)))
    b.getAttributeForEach = each((ns, a) => rRes(ns.map(n => n.getAttribute(a))))
    // getAttributesForEach backs CurrentAttributesForEach: a pure snapshot of the named raw HTML
    // attributes for each match.  Absent attributes come back as null (no two-axis polling here).
    b.getAttributesForEach = each((ns, names) => rRes(ns.map(n => names.reduce((m, a) => {
        m[a] = n.getAttribute(a)
        return m
    }, {}))))
    // getAttributesP backs GetAttribute/GetAttributes: poll until the element is present AND every
    // REQUIRED named attribute is present (getAttribute !== null); AllowMissing names never block.
    // When it is NOT ready the response carries a diagnostic ({element, undefined}) instead of a value,
    // so a timeout can say "the element was there the whole time; the ATTRIBUTE never appeared" and
    // name AllowMissing.  {success:false} still means "retry" - nothing branches on the diagnostic.
    b.getAttributesP = poll((n, specs) => {
        let result = {}, ready = true, undef = []
        for (const spec of specs) {
            let { name, required } = parseNameSpec(spec)
            let v = n.getAttribute(name)
            if (required && v === null) { ready = false; undef.push(name) }
            result[name] = v
        }
        return ready ? rRes(result) : { success: false, result: { element: describeEl(n), undefined: undef } }
    })
    b.hasAttribute = one((n, a) => r(n.hasAttribute(a)))
    b.isFocused = one(n => r(n === document.activeElement, "DOM element is not focused"))
    // isChecked backs BeChecked.  An element with no `checked` property AT ALL - the classic "I selected
    // the wrapping <label>/<div>, not the <input>" mistake - is an ERROR, not merely "not checked":
    // reading the missing property and coercing undefined to false would make ShouldNot(b.BeChecked())
    // pass forever against an element that could never be checked.  A real input answers normally,
    // whether or not it is checked.
    b.isChecked = one(n => {
        if (!("checked" in n)) return rErr(`${describeEl(n)} has no "checked" property (did you select the label or wrapper rather than the input?) for selector`)
        return r(n.checked === true, "DOM element is not checked")
    })
    // computedStyleValue resolves a computed CSS property.  getPropertyValue is the canonical resolver -
    // it handles CSS custom properties ("--stage") and kebab-case names ("z-index").  When it yields ""
    // we fall back to camelCase indexing so legacy camelCase names ("backgroundColor") still resolve.
    // pseudo, when given, is the pseudo-element name ("::before") handed straight to getComputedStyle.
    let computedStyleValue = (n, p, pseudo) => {
        let cs = (n.ownerDocument.defaultView || window).getComputedStyle(n, pseudo)
        let v = cs.getPropertyValue(p)
        return (v === "" && (p in cs)) ? cs[p] : v
    }
    // styleRead builds the computed-style handlers, the one family that may be handed a pseudo-element locator:
    // it resolves the locator's host element and passes the pseudo name on to the read.
    let styleRead = (combinator, read) => (s, p) => { let [host, pseudo] = splitPseudo(s); return combinator(n => read(n, p, pseudo))(host) }
    b.getComputedStyle = styleRead(one, (n, p, pseudo) => rRes(computedStyleValue(n, p, pseudo)))
    // getComputedStyleP backs GetComputedStyle: poll until the element is present, then return the
    // resolved value (custom properties included).
    b.getComputedStyleP = styleRead(poll, (n, p, pseudo) => rRes(computedStyleValue(n, p, pseudo)))
    // getComputedStyleNumericP backs GetComputedStyleNumeric/HaveComputedStyleNumeric: once the element
    // is present, return the leading numeric part of the resolved value (parseFloat, so "16px" -> 16,
    // "1.5" -> 1.5).  A non-numeric value ("none", "auto") is a hard error, not a wait-forever, so the
    // caller fails fast with a clear message instead of timing out.  one() (not poll()) so a MISSING
    // element errors: HaveComputedStyleNumeric is a matcher, and its documented sibling
    // HaveComputedStyle reads through the one()-based getComputedStyle - both must reject
    // ShouldNot(...) against an element that never exists rather than pass vacuously.
    b.getComputedStyleNumericP = styleRead(one, (n, p, pseudo) => {
        let raw = computedStyleValue(n, p, pseudo)
        let v = parseFloat(raw)
        if (isNaN(v)) return rErr(`computed style "${p}" is "${raw}", which is not numeric`)
        return rRes(v)
    })
    // normalizeColor normalizes any CSS <color> (including a var(--token) chain, which inherits the
    // document's custom properties through a throwaway probe appended to <body>) to the browser's
    // canonical resolved form ("rgb(...)"/"rgba(...)").  It has no selector - callers invoke it
    // directly.  An unparseable color is an error (the browser leaves style.color untouched).
    b.normalizeColor = (input) => {
        let probe = document.createElement("span")
        probe.style.color = input
        if (probe.style.color === "") return rErr(`"${input}" is not a valid CSS color`)
        probe.style.display = "none"
        document.body.appendChild(probe)
        let resolved = getComputedStyle(probe).color
        document.body.removeChild(probe)
        return rRes(resolved)
    }
    b.hasProperty = one((n, p) => {
        let v = n
        for (const subP of p.split(".")) {
            if (!(subP in v)) return r(false)
            v = v[subP]
        }
        return r(true)
    })
    // resolveProperty walks a dot-delimited property path on node n.  found reports whether the whole
    // path resolved (the "defined" axis for two-axis polling); value is the (array/object-normalized)
    // leaf, or null when the path doesn't resolve.
    let resolveProperty = (n, p) => {
        let v = n
        for (const subP of p.split(".")) {
            if (!(subP in v)) return { found: false, value: null }
            v = v[subP]
        }
        if (v !== null && v !== undefined && !Array.isArray(v) && (typeof v == "object") && (typeof v[Symbol.iterator] == "function")) {
            v = Array.from(v)
        } else if (v instanceof DOMStringMap) {
            v = { ...v }
        }
        return { found: true, value: v }
    }
    b.getProperty = one((n, p) => rRes(resolveProperty(n, p).value))
    b.getPropertyForEach = each((ns, p) => rRes(ns.map(n => b.getProperty(n, p).result)))
    // eachHasProperty backs the existence-only form of EachHaveProperty.  It resolves the property on
    // every match itself (rather than delegating to getPropertyForEach) because it needs BOTH axes of
    // resolveProperty: `found` is what distinguishes "undefined" from "defined but null", and that
    // distinction IS the question the existence-only form asks.  result carries {count, values}: count
    // lets the Go matcher fail on an empty set with a clear "no elements matched" message rather than a
    // vacuous pass, and values - the very same []any the value-matching form produces - is what
    // .Capture() hands back.
    b.eachHasProperty = each((ns, p) => {
        let resolved = ns.map(n => resolveProperty(n, p))
        return { success: ns.length > 0 && resolved.every(x => x.found), result: { count: ns.length, values: resolved.map(x => x.value) } }
    })
    b.getProperties = one((n, ps) => rRes(ps.reduce((m, p) => {
        m[p] = b.getProperty(n, p).result
        return m
    }, {})))
    b.getPropertiesForEach = each((ns, ps) => rRes(ns.map(n => b.getProperties(n, ps).result)))
    // getPropertiesP backs GetProperty/GetProperties: poll until the element is present AND every
    // REQUIRED named property is defined (the path resolves); AllowMissing names return null and never
    // block.  The result map is keyed by the plain property name (matching Go's nameOf).
    // When it is NOT ready the response carries a diagnostic ({element, undefined}) instead of a value,
    // so a timeout can say "the element was there the whole time; the PROPERTY never appeared" and
    // name AllowMissing.  {success:false} still means "retry" - nothing branches on the diagnostic.
    b.getPropertiesP = poll((n, specs) => {
        let result = {}, ready = true, undef = []
        for (const spec of specs) {
            let { name, required } = parseNameSpec(spec)
            let resolved = resolveProperty(n, name)
            if (required && !resolved.found) { ready = false; undef.push(name) }
            result[name] = resolved.found ? resolved.value : null
        }
        return ready ? rRes(result) : { success: false, result: { element: describeEl(n), undefined: undef } }
    })
    b.setProperty = one((n, p, v) => {
        p = p.split(".")
        for (const subP of p.slice(0, -1)) {
            if (!(subP in n)) return rErr(`could not resolve property component ".${subP}"`)
            n = n[subP]
        }
        n[p[p.length - 1]] = v
        return r()
    })
    b.setPropertyForEach = each((ns, p, v) => {
        for (const n of ns) {
            let res = b.setProperty(n, p, v)
            if (!res.success) return res
        }
        return r()
    })
    let invokeOnImpl = (n, f, ...args) => {
        if (!(f in n) || (typeof n[f] != "function")) return rErr(`element does not implement "${f}"`)
        return rRes(n[f](...args))
    }
    b.invokeOn = one(invokeOnImpl)
    b.invokeOnP = poll(invokeOnImpl) // InvokeOn: missing element retries; undefined method / throw fail fast
    b.invokeOnEach = each((ns, f, ...args) => rRes(ns.map(n => invokeOnImpl(n, f, ...args).result)))
    let invokeWithImpl = (n, script, ...args) => rRes(eval(script)(n, ...args))
    b.invokeWith = one(invokeWithImpl)
    b.invokeWithP = poll(invokeWithImpl) // InvokeWith: missing element retries; thrown JS fails fast
    b.invokeWithEach = each((ns, script, ...args) => rRes(ns.map(n => invokeWithImpl(n, script, ...args).result)))

    // --- Geometry getters (pollable) ---------------------------------------------------------------
    // Every geometry probe splits ABSENT from NOT-YET-LAID-OUT, and the split is load-bearing:
    //   - element absent          -> an ERROR (the same message one() raises).  These probes back
    //                                matchers, and Gomega only counts an assertion satisfied when the
    //                                match result is the desired one AND there is no error - so without
    //                                the error, ShouldNot(b.BeInViewport()) would pass INSTANTLY against
    //                                an element that never rendered.  The error keeps the negation honest
    //                                in both directions (and, under Eventually, still just retries).
    //   - present but degenerate -> {success:false} with result.unmeasured describing the box (and, for a
    //     (a zero-area box)          probe of several, which one), no error.  The getters retry on it; the
    //                                matchers turn it into an error naming the element, because "could not
    //                                measure" is no answer either way and a negated matcher must not pass on it.
    // A selector built with Locator.AllowZeroSize skips the gate: its box is read as it stands, even 0x0.
    // unmeasured is that degenerate response, or null when n can be measured (laid out, or zero-size allowed).
    // An element with no box at all (getClientRects() is empty) also reports noBox and its computed display.
    let unmeasured = (n, s, extra) => {
        if (zeroOK(s)) return null
        let x = n.getBoundingClientRect()
        if (x.width > 0 && x.height > 0) return null
        // no box at all (display: none/contents, or inside one) is told apart from a laid-out zero-size box: AllowZeroSize would only read 0x0 at the origin
        let noBox = n.getClientRects().length === 0 ? { noBox: true, display: getComputedStyle(n).display } : null
        return { success: false, result: { unmeasured: Object.assign({ width: x.width, height: x.height }, noBox, extra) } }
    }
    // boundingBoxP backs BoundingBox/HaveBoundingBox: wait until the element is present AND has a
    // non-degenerate layout box (width>0 && height>0 - actually laid out, not merely in the DOM), then
    // return its viewport-relative rectangle.
    b.boundingBoxP = (s) => one(n => unmeasured(n, s) || rRes(boxOf(n)))(s)
    // scrollOffsetP backs ScrollOffset/HaveScrollOffset: once the (scroll container) element is present,
    // report its current scroll position and the maximum scrollable offsets (scroll size minus client
    // size) so a spec can assert "scrolled to / near the bottom" without hand-rolled JS.
    b.scrollOffsetP = one(n => rRes({ top: n.scrollTop, left: n.scrollLeft, maxTop: n.scrollHeight - n.clientHeight, maxLeft: n.scrollWidth - n.clientWidth }))
    // offsetWithinP backs OffsetTopWithin/OffsetLeftWithin/HaveOffsetTopWithin: wait until BOTH the
    // element and the container are present and the element has a non-degenerate box, then report the
    // element's viewport offset minus the container's - i.e. how far below/right of the container's
    // top-left edge the element currently sits (the "scrolled near the top of the pane" measurement).
    // The container arrives as an already-encoded selector (Go encodes it) so sel() resolves it directly.
    // Either endpoint being absent is an error that names WHICH selector went missing.
    b.offsetWithinP = (s, containerSel) => {
        let n = sel(s)
        if (!n) return notFound(s)
        let c = sel(containerSel)
        if (!c) return notFound(containerSel, "container ")
        let u = unmeasured(n, s)
        if (u) return u
        let nr = n.getBoundingClientRect(), cr = c.getBoundingClientRect()
        return rRes({ top: nr.top - cr.top, left: nr.left - cr.left })
    }
    // boxOf normalizes an element into the {top,...,centerX,centerY,clientWidth,clientHeight} shape Go's
    // newBox reads.  width/height/bottom/right come from getBoundingClientRect (border-box, includes the
    // scrollbar gutter); clientWidth/clientHeight are the scrollbar-excluded client box.
    let boxOf = (el) => { let x = el.getBoundingClientRect(); return { top: x.top, left: x.left, width: x.width, height: x.height, bottom: x.bottom, right: x.right, centerX: x.left + x.width / 2, centerY: x.top + x.height / 2, clientWidth: el.clientWidth, clientHeight: el.clientHeight } }
    // relativeBoxesP backs the pairwise geometry matchers (BeAbove/BeBelow/BeLeftOf/BeRightOf/Encloses/
    // Overlaps) and GetGapBetween/HaveGapBetween: poll until BOTH elements are present and laid out
    // (non-degenerate boxes), then read both viewport rectangles in a SINGLE eval so the relation is
    // judged at one layout instant.  Splitting into two BoundingBox reads loses that atomicity - a
    // mid-layout frame could satisfy neither-yet-both.  otherSel arrives already-encoded (Go encodes it).
    // Either endpoint being absent is an error that names WHICH selector went missing; a present-but-
    // degenerate box is unmeasured, naming the side.
    b.relativeBoxesP = (s, otherSel) => {
        let n = sel(s)
        if (!n) return notFound(s)
        let o = sel(otherSel)
        if (!o) return notFound(otherSel, "other ")
        return unmeasured(n, s, { side: "subject" }) || unmeasured(o, otherSel, { side: "other" }) || rRes({ a: boxOf(n), b: boxOf(o) })
    }
    // many backs the N-element reads: it resolves the subject s plus a list of already-encoded selectors
    // (Go and the engine encode them) in ONE eval and hands every node to cb, so whatever cb reads is
    // observed at a single layout instant.  all lists the slots that expand into EVERY element their
    // selector matches, in document order, inline; the rest take their first match.  cb gets the flat
    // node list and, parallel to it, the slot each node came from.  A slot that matches nothing is the
    // usual not-found error, with result.missing carrying its index so the caller can name WHICH one in
    // its own terms - unless the slot is listed in allowNone, when it contributes no nodes.
    let many = (cb, allowNone) => (s, others, all, ...args) => {
        let ss = [s, ...(others || [])], ns = [], slots = []
        for (let i = 0; i < ss.length; i++) {
            let found = (all || []).includes(i) ? selEach(ss[i]) : [sel(ss[i])].filter(n => !!n)
            if (!found.length && (allowNone || []).includes(i)) continue
            if (!found.length) { let e = notFound(ss[i]); e.error += ` (selector ${i + 1} of ${ss.length})`; e.result = { missing: i }; return e }
            for (let n of found) { ns.push(n); slots.push(i) }
        }
        return cb(ns, slots, ...args)
    }
    // computedStylesP backs HaveSameComputedStyleAs: props holds one list of property names per slot, so
    // each side can read a different property.  Every value is read in one eval through computedStyleValue
    // and trimmed (custom properties can come back with leading whitespace), as one array of values per
    // element in selector order.
    // Any side may be a pseudo-element locator, so each is split before many() resolves the hosts.
    b.computedStylesP = (s, others, all, props) => {
        let split = [s, ...(others || [])].map(splitPseudo)
        return many((ns, slots) => rRes(ns.map((n, i) => props[slots[i]].map(p => computedStyleValue(n, p, split[slots[i]][1]).trim()))))(split[0][0], split.slice(1).map(x => x[0]), all)
    }
    // boundingBoxesP backs GetBoundingBoxes/HaveBoundingBoxes: every box, in order, once all the
    // elements are present and laid out.  A degenerate box is unmeasured, reporting its slot and (for an
    // all-matches slot) which of that slot's matches it was.  A slot built with AllowZeroSize is read as it
    // stands.  opts lists the all-matches slots that may match nothing (allowNone) and those whose
    // zero-size matches are dropped (skipZeroSize); a skipZeroSize slot left with no match to read, and no
    // allowNone, is unmeasured too.
    b.boundingBoxesP = (s, others, all, opts) => {
        let ss = [s, ...(others || [])], skip = (opts && opts.skipZeroSize) || [], none = (opts && opts.allowNone) || []
        for (let i of skip) if (zeroOK(ss[i])) refuseArgument(`SkipZeroSize cannot be combined with an AllowZeroSize locator (selector ${i + 1} of ${ss.length}): one drops zero-size boxes, the other keeps them`)
        return many((ns, slots) => {
            let kept = [], keptSlots = []
            ns.forEach((n, i) => { if (skip.includes(slots[i]) && unmeasured(n, ss[slots[i]])) return; kept.push(n); keptSlots.push(slots[i]) })
            for (let i of skip) if (slots.includes(i) && !keptSlots.includes(i) && !none.includes(i)) return { success: false, result: { unmeasured: { slot: i, skipped: true } } }
            for (let j = 0; j < kept.length; j++) {
                let u = unmeasured(kept[j], ss[keptSlots[j]], { slot: keptSlots[j], match: j - keptSlots.indexOf(keptSlots[j]) })
                if (u) return u
            }
            return rRes(kept.map(boxOf))
        }, none)(s, others, all)
    }
    // inViewportP backs BeInViewport: once the element is present and laid out, report its rect alongside
    // the layout viewport size so Go can test on-screen-ness (does the box intersect the visible window).
    // Distinct from isVisible, which only checks the element is rendered at all - an element can be laid
    // out yet scrolled entirely out of view.
    b.inViewportP = (s) => one(n => {
        let u = unmeasured(n, s)
        if (u) return u
        let x = n.getBoundingClientRect()
        return rRes({ top: x.top, left: x.left, bottom: x.bottom, right: x.right, vw: window.innerWidth, vh: window.innerHeight })
    })(s)
    // documentOrderP backs BePrecededBy/BeFollowedBy: once BOTH elements are present, return
    // compareDocumentPosition of other relative to the element so Go can test precedes/follows in
    // document order.  No layout gating - document order is structural, not geometric.  otherSel arrives
    // already-encoded.  Either endpoint being absent is an error that names WHICH selector went missing.
    b.documentOrderP = (s, otherSel) => {
        let n = sel(s)
        if (!n) return notFound(s)
        let o = sel(otherSel)
        if (!o) return notFound(otherSel, "other ")
        return rRes(n.compareDocumentPosition(o))
    }

    b.outline = () => {
        const PRUNE_TAGS = new Set(["script", "style", "svg"])
        const SELF_CLOSING = new Set(["area","base","br","col","embed","hr","img","input","link","meta","param","source","track","wbr"])
        const serializeAttrs = (el) => {
            let out = ""
            for (const a of el.attributes) out += ` ${a.name}="${a.value.replace(/"/g, "&quot;")}"`
            return out
        }
        const walk = (node, depth) => {
            const indent = "  ".repeat(depth)
            if (node.nodeType === Node.TEXT_NODE) {
                const t = node.textContent.replace(/\s+/g, " ").trim()
                return t ? indent + t + "\n" : ""
            }
            if (node.nodeType !== Node.ELEMENT_NODE) return ""
            const tag = node.tagName.toLowerCase()
            const open = indent + "<" + tag + serializeAttrs(node) + ">"
            if (SELF_CLOSING.has(tag)) return open + "\n"
            if (PRUNE_TAGS.has(tag)) return open + "…</" + tag + ">\n"
            let children = ""
            for (const child of node.childNodes) children += walk(child, depth + 1)
            return open + "\n" + children + indent + "</" + tag + ">\n"
        }
        let out = ""
        for (const child of document.body.childNodes) out += walk(child, 0)
        return rRes(out)
    }

    // guarded validates a handler's selectors (checkArgs) before it runs, and turns a refusal (see refuse)
    // into the fatal error response Go and the engine stop polling on.  An async handler's refusal arrives as
    // a rejection.
    let refusal = (e) => {
        if (e && e.refused) return e.argument ? { error: e.refused, fatal: true, argument: true } : { error: e.refused, fatal: true }
        throw e
    }
    let guarded = (name, f) => (...args) => {
        try {
            checkArgs(name, args)
            let v = f(...args)
            return v && typeof v.then == "function" ? v.catch(refusal) : v
        } catch (e) {
            return refusal(e)
        }
    }
    window["_biloba"] = Object.fromEntries(Object.entries(b).map(([k, f]) => [k, typeof f == "function" ? guarded(k, f) : f]))
}
