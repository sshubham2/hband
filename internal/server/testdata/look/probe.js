({
  // bare reads the painted look of each kind of element on bare.html, a page with
  // no stylesheet of its own: the browser's default for the scheme in force.
  bare() {
    const get = (id) => document.getElementById(id);
    const paint = (el, pseudo) => {
      const s = getComputedStyle(el, pseudo);
      return { bg: s.backgroundColor, bs: s.borderTopStyle, bw: s.borderTopWidth, bc: s.borderTopColor, r: s.borderTopLeftRadius,
        color: s.color, display: s.display, bbs: s.borderBottomStyle, bbc: s.borderBottomColor };
    };
    const out = { a: paint(get("a")), button: paint(get("button")), text: paint(get("text")), select: paint(get("select")),
      textarea: paint(get("textarea")), file: paint(get("file"), "::file-selector-button"), summary: paint(get("summary")),
      th: paint(get("th")), td: paint(get("td")), img: paint(get("img")), iframe: paint(get("iframe")) };
    // The overflow the browser gives each kind of element itself (a textarea scrolls, an iframe clips), so
    // look() can tell a box the stylesheet made scroll or clip from one the browser always draws that way.
    for (const k of Object.keys(out)) out[k].ox = getComputedStyle(get(k)).overflowX;
    return out;
  },

  // The drawn avatars of the page, in document order.
  drawnAvatars() {
    return [...document.querySelectorAll("img.avatar")].filter((el) => el.getClientRects().length > 0 && getComputedStyle(el).visibility === "visible");
  },

  // avatars lists up to `per` drawn avatars of each kind (the header's, a byline's, the
  // report author's under the title, a Blocked users heading's) by their place in drawnAvatars, and whether each one's
  // image failed to load. A pixel check in the caller judges what is painted inside
  // each box: the probe cannot read pixels, and a broken image's glyph is not in the
  // DOM or in any computed style.
  avatars(per) {
    const kinds = {};
    const list = [];
    this.drawnAvatars().forEach((el, i) => {
      const kind = el.closest(".site-header") ? "header" : el.closest(".byline") ? "byline" : el.closest(".meta") ? "meta" : el.closest(".blocked-account h2") ? "heading" : "other";
      kinds[kind] = (kinds[kind] || 0) + 1;
      if (kinds[kind] <= per) list.push({ i, kind, broken: el.complete && el.naturalWidth === 0, pending: !el.complete });
    });
    return { list };
  },

  // avatarBox scrolls avatar i to the middle of the viewport and returns its box in
  // viewport coordinates, with the viewport width the screenshot is taken at.
  avatarBox(i) {
    const el = this.drawnAvatars()[i];
    el.scrollIntoView({ block: "center", inline: "nearest" });
    const r = el.getBoundingClientRect();
    return { x: r.left, y: r.top, w: r.width, h: r.height, iw: innerWidth };
  },

  // look measures the page in front of it and returns what is wrong with it, as
  // lines that start with a code (fit, default-link, contrast, ...). args.only is
  // "contrast" for the passes that re-measure a forced hover or focus state.
  look(args) {
    const out = [];
    const seen = {};
    const stats = {};
    const de = document.documentElement;
    const path = (el) => {
      if (!el || el === document) return "document";
      let s = el.tagName.toLowerCase();
      if (el.id) s += "#" + el.id;
      if (typeof el.className === "string" && el.className.trim()) s += "." + el.className.trim().split(/\s+/).join(".");
      const t = (el.textContent || "").trim().replace(/\s+/g, " ").slice(0, 24);
      return s + (t ? " \"" + t + "\"" : "");
    };
    const bad = (code, el, msg) => out.push(code + ": " + path(el) + " " + msg);
    const rgb = (s) => {
      const m = /^rgba?\(([^)]+)\)$/.exec(s || "");
      if (!m) return null;
      const p = m[1].split(/[ ,\/]+/).filter(Boolean).map(Number);
      if (p.length < 3 || p.some((n) => Number.isNaN(n))) return null;
      return { r: p[0], g: p[1], b: p[2], a: p.length > 3 ? p[3] : 1 };
    };
    const lin = (v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); };
    const lum = (c) => 0.2126 * lin(c.r) + 0.7152 * lin(c.g) + 0.0722 * lin(c.b);
    const ratio = (a, b) => { const x = lum(a), y = lum(b); return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05); };
    const visible = (el) => el.getClientRects().length > 0 && getComputedStyle(el).visibility === "visible";
    // bgOf is the opaque colour behind an element: its own fill, or the nearest
    // ancestor's. null means the backdrop cannot be measured (a translucent fill or
    // an image), which fails the check instead of passing it.
    const bgOf = (el) => {
      for (let n = el; n; n = n.parentElement) {
        const s = getComputedStyle(n);
        if (s.backgroundImage !== "none") return null;
        const c = rgb(s.backgroundColor);
        if (!c) return null;
        if (c.a === 1) return c;
        if (c.a > 0) return null;
      }
      return null;
    };
    const same = (a, b, keys) => keys.every((k) => a[k] === b[k]);

    const forced = args.only === "contrast";

    if (!forced) {
      // (a) one stylesheet, no inline style, the script count the page owes.
      if (document.querySelectorAll("style").length) bad("inline-style", de, "a style element");
      if (document.querySelectorAll("[style]").length) bad("inline-style", de, "a style attribute");
      const sheets = [...document.styleSheets].map((s) => s.href || "inline");
      if (sheets.length !== 1 || !sheets[0].endsWith("/static/site.css")) bad("sheets", de, "style sheets " + JSON.stringify(sheets));
      const scripts = document.querySelectorAll("script").length;
      if (scripts !== args.scripts) bad("script-count", de, scripts + " script tags, want " + args.scripts);

      // (c) no horizontal scroll, against the width asked for. A mobile page that
      // overflows widens its layout viewport, so innerWidth is held to the request too.
      stats.scrollWidth = de.scrollWidth; stats.innerWidth = innerWidth; stats.clientWidth = de.clientWidth;
      if (args.mobile) {
        if (de.scrollWidth > args.width) bad("fit", de, "scrollWidth " + de.scrollWidth + " > " + args.width);
        if (innerWidth !== args.width) bad("fit", de, "innerWidth " + innerWidth + " != " + args.width + ": the layout viewport widened to fit the page");
      } else if (de.scrollWidth > de.clientWidth) {
        bad("fit", de, "scrollWidth " + de.scrollWidth + " > clientWidth " + de.clientWidth);
      }

      // (e) an opaque page background, which the caller compares across schemes.
      const hb = rgb(getComputedStyle(de).backgroundColor);
      stats.htmlBg = getComputedStyle(de).backgroundColor;
      if (!hb || hb.a !== 1) bad("html-bg", de, "html background " + stats.htmlBg + " is not opaque");

      // (b) nothing left at the browser default, judged on what is painted.
      const bare = args.bare;
      for (const el of document.querySelectorAll("a[href]")) {
        if (!visible(el)) continue;
        if (getComputedStyle(el).color === bare.a.color) bad("default-link", el, "has the browser's link colour " + bare.a.color);
      }
      const paint = (el, pseudo) => {
        const s = getComputedStyle(el, pseudo);
        return { bg: s.backgroundColor, bs: s.borderTopStyle, bw: s.borderTopWidth, bc: s.borderTopColor, r: s.borderTopLeftRadius };
      };
      const painted = ["bg", "bs", "bc", "r"];
      for (const el of document.querySelectorAll("button")) {
        if (visible(el) && same(paint(el), bare.button, painted)) bad("default-button", el, "is drawn as the browser draws a button");
      }
      for (const el of document.querySelectorAll("input, select, textarea")) {
        if (!visible(el)) continue;
        const type = el.tagName === "INPUT" ? (el.getAttribute("type") || "text") : "";
        if (el.tagName === "INPUT" && type === "file") {
          if (same(paint(el, "::file-selector-button"), bare.file, painted)) bad("default-file", el, "its choose-file button is the browser's");
          continue;
        }
        if (el.tagName === "INPUT" && type !== "text") continue;
        const key = el.tagName === "INPUT" ? "text" : el.tagName.toLowerCase();
        if (same(paint(el), bare[key], painted)) bad("default-" + key, el, "is drawn as the browser draws it");
      }
      for (const el of document.querySelectorAll("summary")) {
        if (!visible(el)) continue;
        const s = getComputedStyle(el);
        if (s.color === bare.summary.color && s.display === bare.summary.display) bad("default-summary", el, "is a plain disclosure triangle");
      }
      for (const el of document.querySelectorAll("th, td")) {
        if (!visible(el)) continue;
        const s = getComputedStyle(el);
        const b = el.tagName === "TH" ? bare.th : bare.td;
        if (s.color === b.color && s.backgroundColor === b.bg && s.borderBottomStyle === b.bbs && s.borderBottomColor === b.bbc) {
          bad("default-" + el.tagName.toLowerCase(), el, "is drawn as the browser draws a table cell");
        }
      }

      // (g) the role each bound control has to compute, by where it sits.
      const t = args.tokens;
      const roles = [
        ["accent page-head action", ".page-head .primary", "accent", "onAccent", "fill"],
        ["current admin nav item", ".admin-nav a[aria-current=page]", "surface2", "text", "fill"],
        ["danger confirm in .remove", ".remove form button", "danger", "onDanger", "fill"],
        ["danger confirm in .block", ".block form button", "danger", "onDanger", "fill"],
        ["danger delete", "form[action$=\"/delete\"] button", "danger", "onDanger", "fill"],
        ["accent sign in", ".signin", "accent", "onAccent", "fill"],
        ["accent post comment", ".comments > form button", "accent", "onAccent", "fill"],
        ["accent post reply", ".reply form button", "accent", "onAccent", "fill"],
        ["accent send feedback", ".feedback form button", "accent", "onAccent", "fill"],
        ["accent send reply", ".feedback-inbox form button", "accent", "onAccent", "fill"],
        ["accent upload", "form[action=\"/admin/reports\"] button", "accent", "onAccent", "fill"],
        // The signed-out prompts are links (a contextual hint rule would draw them as muted text), so each place
        // one sits is judged as a link: --anchor, not the hint's muted colour.
        ["sign-in prompt in the band", "a.vote-hint", "", "anchor", "text"],
        ["sign-in prompt in the comments", ".comments .comment-hint a", "", "anchor", "text"],
        ["sign-in prompt in the feedback sheet", ".feedback .feedback-hint a[href^=\"/auth/\"]", "", "anchor", "text"],
        ["danger summary of .remove", ".remove > summary", "", "danger", "text"],
        ["danger summary of .block", ".block > summary", "", "danger", "text"],
        ["danger summary of .delete", ".delete > summary", "", "danger", "text"],
      ];
      for (const [name, sel, bgKey, fgKey, kind] of roles) {
        for (const el of document.querySelectorAll(sel)) {
          if (!visible(el)) continue;
          seen[name] = (seen[name] || 0) + 1;
          const s = getComputedStyle(el);
          if (kind === "fill" && s.backgroundColor !== t[bgKey]) bad("role", el, name + ": fill " + s.backgroundColor + ", want " + t[bgKey]);
          if (s.color !== t[fgKey]) bad("role", el, name + ": text " + s.color + ", want " + t[fgKey]);
        }
      }

      // A page-head action that is not the primary one is the neutral button, never the accent or the danger fill.
      for (const el of document.querySelectorAll(".page-head form button:not(.primary)")) {
        if (!visible(el)) continue;
        seen["neutral page-head action"] = (seen["neutral page-head action"] || 0) + 1;
        const s = getComputedStyle(el);
        if (s.backgroundColor === t.accent || s.backgroundColor === t.danger) bad("role", el, "a neutral page-head action has the fill " + s.backgroundColor);
      }

      // The admin tab strip is drawn on the admin pages and on no other page, once, with
      // its current item marked. At phone width it is one row of three, inside the width.
      const navs = document.querySelectorAll("nav.admin-nav");
      const wantNav = args.adminNav ? 1 : 0;
      if (navs.length !== wantNav) bad("admin-nav", de, navs.length + " admin sidebars, want " + wantNav);
      if (wantNav) {
        const current = navs[0].querySelectorAll("a[aria-current=page]").length;
        if (current !== 1) bad("admin-nav", navs[0], current + " items marked as the current page, want 1");
        if (args.mobile) {
          const links = [...navs[0].querySelectorAll("a")];
          const tops = new Set(links.map((a) => Math.round(a.getBoundingClientRect().top)));
          const right = Math.max(...links.map((a) => a.getBoundingClientRect().right));
          if (tops.size !== 1) bad("admin-nav", navs[0], "the sidebar is " + tops.size + " rows at " + args.width + " px, want one");
          if (right > args.width) bad("admin-nav", navs[0], "the sidebar reaches " + right + " px, past the " + args.width + " px viewport");
        }
      }

      // The thread is unboxed: a body at the depth cap keeps the width the model gives it.
      let atCap = 0;
      for (const el of document.querySelectorAll(".comment .body")) {
        if (!visible(el)) continue;
        let depth = 1;
        for (let n = el.parentElement; n; n = n.parentElement) if (n.classList.contains("replies")) depth++;
        if (depth === args.cap) {
          atCap++;
          const w = el.getBoundingClientRect().width;
          if (w < args.minBody) bad("thread-width", el, "a body at depth " + depth + " is " + w + " px wide, want at least " + args.minBody);
        }
      }
      stats.atCap = atCap;
      stats.details = document.querySelectorAll("details").length;
      stats.toggles = document.querySelectorAll("button.toggle").length;

      // The page-top of the first drawn instance of each kind of control the caller names, and the page's
      // height: what the engine's 4000 px picture can see of the screen as it loads.
      // A kind first drawn inside an open pop-up is judged against the pop-up, not the page: its top minus the
      // pop-up's top, at the scroll the landing left, has to be inside the pop-up's own height. Content scrolled
      // above the pop-up's box counts as reached; content below its bottom is reported as far past any picture.
      stats.tops = {};
      for (const [name, sel] of Object.entries(args.kinds || {})) {
        for (const el of document.querySelectorAll(sel)) {
          if (!visible(el)) continue;
          const pop = el.closest(":popover-open");
          if (pop) {
            const rel = el.getBoundingClientRect().top - pop.getBoundingClientRect().top;
            stats.tops[name] = rel < pop.clientHeight ? Math.max(0, Math.round(rel)) : 1000000;
          } else {
            stats.tops[name] = Math.round(el.getBoundingClientRect().top + scrollY);
          }
          break;
        }
      }
      stats.height = de.scrollHeight;

      // (h) no box scrolls or clips sideways inside itself, and nothing is fixed or sticky. Computed values, so
      // every spelling of the CSS is caught. A body clips by design (.body is pre-wrap and breaks anywhere, so it
      // never cuts text), and a textarea, an iframe, an image or a file picker is drawn that way by the browser:
      // each is compared with the same element on bare.html, which has no stylesheet.
      const ownOverflow = (el) => {
        const tag = el.tagName;
        const key = tag === "A" ? "a" : tag === "INPUT" ? ((el.getAttribute("type") || "text") === "file" ? "file" : "text") : tag.toLowerCase();
        return args.bare[key] ? args.bare[key].ox : "visible";
      };
      for (const el of document.body.querySelectorAll("*")) {
        if (el.getClientRects().length === 0 || el.tagName === "OPTION") continue;
        const s = getComputedStyle(el);
        // The one exemption is an open pop-up: the browser's own [popover] rule makes it fixed and lets it scroll
        // vertically (overflow auto), so it is exempt from fixed, and from overflow-x auto only while it does not
        // scroll sideways. A box inside a pop-up, or a sticky box anywhere, is judged like any other.
        const open = el.matches(":popover-open");
        if (s.position === "sticky" || (s.position === "fixed" && !open)) bad("position", el, "is " + s.position + ": a band over the page covers the target of a fragment");
        if (s.overflowX !== "visible" && s.overflowX !== ownOverflow(el) && !el.matches(".body") && !(open && s.overflowX === "auto" && el.scrollWidth <= el.clientWidth)) bad("overflow", el, "has overflow-x " + s.overflowX + ": a box that scrolls or clips sideways hides what does not fit");
      }

      // (i) nothing is drawn on top of anything else, and the report frame has no rail card on it.
      const overlapSel = "a, button, input, select, textarea, summary, label, h1, h2, h3, p, li, th, td, time, .meta, .byline, dt, dd, iframe";
      const rails = [...document.querySelectorAll(".rail, .rail *")];
      for (const f of document.querySelectorAll("iframe")) {
        if (!visible(f)) continue;
        const fr = f.getBoundingClientRect();
        for (const el of rails) {
          for (const r of el.getClientRects()) {
            const w = Math.min(fr.right, r.right) - Math.max(fr.left, r.left), h = Math.min(fr.bottom, r.bottom) - Math.max(fr.top, r.top);
            if (w > 2 && h > 2) { bad("overlap", f, "is covered by the rail's " + path(el) + " (" + w.toFixed(0) + " x " + h.toFixed(0) + " px)"); break; }
          }
        }
      }
      // While a pop-up is open it covers the page under it by design, so the overlap loop probes only what is
      // inside it (each element is scrolled to the middle of the pop-up's own box, so what lies below its first
      // screenful is judged too). The check of the frame against the rail above is not affected.
      const openPop = document.querySelector(":popover-open");
      const popScroll = openPop ? openPop.scrollTop : 0;
      let probed = 0;
      for (const el of (openPop || document.body).querySelectorAll(overlapSel)) {
        if (!visible(el) || (el.tagName === "INPUT" && el.type === "hidden")) continue;
        // Inside a closed details only its own summary is drawn.
        const closed = el.closest("details:not([open])");
        if (closed) { const own = closed.querySelector(":scope > summary"); if (!(own && own.contains(el))) continue; }
        el.scrollIntoView({ block: "center", inline: "nearest" });
        probed++;
        for (const r of el.getClientRects()) {
          if (r.width < 4 || r.height < 4) continue;
          const pts = [[r.left + r.width / 2, r.top + r.height / 2]];
          if (el.tagName === "IFRAME") pts.push([r.left + 6, r.top + 6], [r.right - 6, r.top + 6], [r.left + 6, r.bottom - 6], [r.right - 6, r.bottom - 6]);
          let covered = null;
          for (const [x, y] of pts) {
            if (x < 0 || y < 0 || x >= innerWidth || y >= innerHeight) continue;
            const hit = document.elementFromPoint(x, y);
            if (hit && hit !== el && !el.contains(hit) && !hit.contains(el)) { covered = [hit, x, y]; break; }
          }
          if (covered) { bad("overlap", el, "is covered by " + path(covered[0]) + " at (" + Math.round(covered[1]) + "," + Math.round(covered[2]) + ")"); break; }
        }
      }
      window.scrollTo(0, 0);
      if (openPop) openPop.scrollTop = popScroll;
      stats.overlapProbed = probed;
      stats.openPop = openPop ? openPop.id : "";
    }

    // (d) contrast: 4.5 for every text, 3 for every filled or bordered control.
    let minText = 99, texts = 0, controls = 0;
    const skipTag = new Set(["SCRIPT", "STYLE", "OPTION", "HEAD", "TITLE", "META", "LINK", "NOSCRIPT"]);
    for (const el of document.body.querySelectorAll("*")) {
      if (skipTag.has(el.tagName) || !visible(el)) continue;
      const isField = ["BUTTON", "SELECT", "TEXTAREA"].includes(el.tagName) || (el.tagName === "INPUT" && el.type !== "hidden" && el.type !== "checkbox" && el.type !== "radio");
      const ownText = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
      if (!ownText && !isField) continue;
      const fg = rgb(getComputedStyle(el).color), bg = bgOf(el);
      if (!fg || fg.a !== 1) { bad("contrast", el, "text colour " + getComputedStyle(el).color + " cannot be measured"); continue; }
      if (!bg) { bad("contrast", el, "the colour behind the text cannot be measured"); continue; }
      const r = ratio(fg, bg);
      texts++;
      minText = Math.min(minText, r);
      if (r < 4.5) bad("contrast", el, "text " + r.toFixed(2) + ":1, want 4.5");
    }
    const controlSel = "a[href], button, input, select, textarea";
    for (const el of document.body.querySelectorAll(controlSel)) {
      if (!visible(el) || el.disabled || (el.tagName === "INPUT" && (el.type === "hidden" || el.type === "checkbox" || el.type === "radio"))) continue;
      // The tab strip marks its current page with weight, a tint and an underline: that is state, not a
      // control's boundary, and the link's own text is judged for 4.5:1 above.
      if (el.matches(".admin-nav a")) continue;
      const edge = (s) => {
        if (!s || s.borderTopStyle === "none" || parseFloat(s.borderTopWidth) === 0) return null;
        return rgb(s.borderTopColor);
      };
      const isFile = el.tagName === "INPUT" && el.type === "file";
      const s = getComputedStyle(el, isFile ? "::file-selector-button" : undefined);
      const fill = rgb(s.backgroundColor);
      const border = edge(s);
      const hasFill = fill && fill.a > 0, hasBorder = !!border;
      if (!hasFill && !hasBorder) continue;
      if ((hasFill && fill.a !== 1) || (hasBorder && border.a !== 1)) { bad("contrast", el, "a translucent fill or border cannot be measured"); continue; }
      const behind = bgOf(el.parentElement);
      if (!behind) { bad("contrast", el, "the colour behind the control cannot be measured"); continue; }
      // A hover or focus fill is a change of state, not the control's boundary: only a
      // control that had a fill or an edge at rest owes 3:1 in a forced state.
      window.__boundary = window.__boundary || new WeakSet();
      if (forced && !window.__boundary.has(el)) continue;
      if (!forced) window.__boundary.add(el);
      controls++;
      const r = Math.max(hasFill ? ratio(fill, behind) : 0, hasBorder ? ratio(border, behind) : 0);
      if (r < 3) bad("contrast", el, "control edge or fill " + r.toFixed(2) + ":1 against what it sits on, want 3");
    }
    if (args.focus) {
      // A forced :focus-visible ring must exist and be 3:1 against what is behind it.
      for (const el of document.body.querySelectorAll("a[href], button, summary, input, select, textarea")) {
        if (!visible(el) || (el.tagName === "INPUT" && el.type === "hidden")) continue;
        const s = getComputedStyle(el);
        const ring = rgb(s.outlineColor);
        if (s.outlineStyle === "none" || parseFloat(s.outlineWidth) === 0 || !ring || ring.a !== 1) { bad("focus", el, "has no focus ring (outline " + s.outlineStyle + " " + s.outlineWidth + " " + s.outlineColor + ")"); continue; }
        const behind = bgOf(el.parentElement);
        if (!behind) { bad("focus", el, "the colour behind the ring cannot be measured"); continue; }
        const r = ratio(ring, behind);
        if (r < 3) bad("focus", el, "focus ring " + r.toFixed(2) + ":1 against what is behind it, want 3");
      }
    }
    stats.minText = minText; stats.texts = texts; stats.controls = controls;

    if (!forced) {
      // (f) hidden states stay hidden until they apply.
      const note = document.getElementById("feedback-sent");
      if (note) {
        const shown = note.getClientRects().length > 0;
        const want = location.hash === "#feedback-sent";
        stats.note = shown;
        if (shown !== want) bad("hidden-state", note, "drawn=" + shown + ", want " + want);
      }
      for (const b of document.querySelectorAll("button.toggle")) {
        // A toggle inside a closed pop-up is not drawn, with or without the script: only a toggle that is drawn can be hidden.
        if (args.scripts > 0 && !visible(b) && !b.closest("[popover]:not(:popover-open)")) bad("hidden-state", b, "a toggle is still hidden after the script ran");
        const was = b.hidden;
        b.hidden = true;
        if (getComputedStyle(b).display !== "none") bad("hidden-state", b, "a toggle given the hidden attribute is still drawn");
        b.hidden = was;
      }
    }
    return { violations: out, seen, stats };
  },
})
