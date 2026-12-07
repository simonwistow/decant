// cellarport's optional enhancements. Everything here is extra: without
// JavaScript the form posts normally and the result page works as is.
//
//  - when files are chosen, their first lines (only) go to /detect, and the
//    page says which app made them and steers the target choice (not for
//    .xlsx workbooks or JSON, which only the convert step can read);
//  - files can be dropped anywhere on the page;
//  - the form uploads in the background, and the theme animates with the
//    real upload progress (Spill's pool rises; Rack's bottles leave);
//  - downloads become in-memory files (blob: links);
//  - the last target app is remembered in this browser (except on a pair's
//    page, such as /cellartracker-to-invintory, which chooses it).
(() => {
  "use strict";

  const MAX_HEADER = 16 * 1024; // matches the server's limit per file
  const STORE_KEY = "cellarport-to";
  const calm = window.matchMedia("(prefers-reduced-motion: reduce)");
  const theme = document.body.classList.contains("rack") ? "rack" : "spill";
  const words = theme === "rack" ? { busy: "Restacking", done: "Restacked" } : { busy: "Pouring", done: "Poured" };

  function remembered() {
    try { return localStorage.getItem(STORE_KEY) || ""; } catch { return ""; }
  }
  function remember(value) {
    try { localStorage.setItem(STORE_KEY, value); } catch { /* private mode: fine */ }
  }

  // The bytes of a file's first line. A UTF-16 file's line ends at a
  // two-byte newline; anything else at the first 0x0A.
  async function firstLine(file) {
    const bytes = new Uint8Array(await file.slice(0, MAX_HEADER).arrayBuffer());
    let end = bytes.length;
    if (bytes[0] === 0xff && bytes[1] === 0xfe) {
      for (let i = 2; i + 1 < bytes.length; i += 2) if (bytes[i] === 0x0a && bytes[i + 1] === 0) { end = i; break; }
    } else if (bytes[0] === 0xfe && bytes[1] === 0xff) {
      for (let i = 2; i + 1 < bytes.length; i += 2) if (bytes[i] === 0 && bytes[i + 1] === 0x0a) { end = i; break; }
    } else {
      const i = bytes.indexOf(0x0a);
      if (i >= 0) end = i;
    }
    return bytes.subarray(0, end);
  }

  // Whether a file's first bytes start JSON: "{" or "[" after any BOM and
  // white space.
  function isJSON(bytes) {
    let i = bytes[0] === 0xef && bytes[1] === 0xbb && bytes[2] === 0xbf ? 3 : 0;
    while (i < bytes.length && (bytes[i] === 0x20 || bytes[i] === 0x09 || bytes[i] === 0x0d || bytes[i] === 0x0a)) i++;
    return bytes[i] === 0x7b || bytes[i] === 0x5b;
  }

  function base64(bytes) {
    let s = "";
    for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
    return btoa(s);
  }

  function el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  // Steer the target: never the app the files came from, otherwise the
  // remembered one.
  function steer(form, source) {
    const to = form.querySelector("select[name=to]");
    const from = form.querySelector("select[name=from]");
    if (!to) return;
    for (const opt of to.options) opt.disabled = opt.value === source;
    if (to.value === source || to.selectedOptions[0]?.disabled) {
      const want = [...to.options].find((o) => !o.disabled && o.value === remembered()) || [...to.options].find((o) => !o.disabled);
      if (want) to.value = want.value;
    }
    if (from) from.value = source || "auto";
  }

  async function detect(form, input) {
    const out = form.querySelector(".detected");
    if (!out) return;
    const files = [...input.files];
    if (files.length === 0) { out.hidden = true; steer(form, ""); return; }
    let res;
    try {
      const heads = await Promise.all(files.map(firstLine));
      // A workbook (.xlsx, a zip: "PK") can't be recognised from its first
      // bytes, nor JSON (decant's, Cellarion's) from its first line; the
      // server reads them whole on convert.
      if (heads.some((h) => (h[0] === 0x50 && h[1] === 0x4b) || isJSON(h))) { out.hidden = true; steer(form, ""); return; }
      const body = { files: files.map((f, i) => ({ name: f.name, head: base64(heads[i]) })) };
      const r = await fetch("/detect", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      res = await r.json();
    } catch {
      out.hidden = true; // detection is a nicety; the server checks again on convert
      return;
    }
    out.replaceChildren();
    out.hidden = false;
    if (res.error) {
      out.className = "detected bad";
      out.append(el("strong", "", res.error), el("span", "", " Check you've chosen the export files."));
      steer(form, "");
      return;
    }
    out.className = "detected good";
    out.append(el("strong", "", `Looks like ${/^[AEIOU]/.test(res.label) ? "an" : "a"} ${res.label} export`));
    const list = el("ul");
    for (const f of res.files) {
      const li = el("li");
      li.append(el("span", "", f.name), el("small", "", f.kind));
      list.append(li);
    }
    out.append(list);
    steer(form, res.codec);
  }

  // --- the upload and its animation -----------------------------------

  function progress(form, fraction) {
    const button = form.querySelector("button[type=submit]");
    const label = button?.querySelector(".btn-label");
    const pct = Math.round(fraction * 100);
    document.documentElement.style.setProperty("--level", String(fraction));
    if (button) button.style.setProperty("--progress", `${pct}%`);
    if (label) label.textContent = fraction < 1 ? `${words.busy}… ${pct}%` : "Converting…";
    if (theme === "rack" && !calm.matches) {
      const full = [...document.querySelectorAll(".rack-grid .slot:not(.e)")];
      const gone = Math.round(fraction * full.length);
      full.forEach((s, i) => s.classList.toggle("moving", i < gone));
    }
  }

  // Turn embedded data: downloads into in-memory files. (A fetch of a
  // data: URL would need connect-src data:, so decode directly.)
  function blobLinks(root) {
    for (const a of root.querySelectorAll("a[download][href^='data:']")) {
      const m = /^data:([^;,]*)(?:;[^,]*)?;base64,(.*)$/.exec(a.getAttribute("href"));
      if (!m) continue;
      const bin = atob(m[2]);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      a.href = URL.createObjectURL(new Blob([bytes], { type: m[1] || "application/octet-stream" }));
    }
  }

  function swapIn(html) {
    const doc = new DOMParser().parseFromString(html, "text/html");
    document.title = doc.title;
    document.body.replaceChildren(...doc.body.childNodes);
    document.documentElement.style.removeProperty("--level");
    window.scrollTo(0, 0);
    init();
    const h1 = document.querySelector("h1");
    if (h1) { h1.tabIndex = -1; h1.focus({ preventScroll: true }); }
    if (theme === "rack" && !calm.matches) {
      document.querySelectorAll(".rack-grid .slot:not(.e)").forEach((s, i) => {
        s.style.animationDelay = `${i * 35}ms`;
        s.classList.add("arriving");
      });
    }
  }

  function submit(form, event) {
    if (!window.XMLHttpRequest || !window.FormData || !window.DOMParser) return; // the browser posts normally
    event.preventDefault();
    const button = form.querySelector("button[type=submit]");
    const label = button?.querySelector(".btn-label");
    const original = label?.textContent;
    if (button) button.disabled = true;
    document.body.classList.add("busy");
    progress(form, 0);

    const xhr = new XMLHttpRequest();
    xhr.open("POST", form.action);
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) progress(form, e.loaded / e.total); };
    xhr.upload.onload = () => progress(form, 1);
    xhr.onload = () => {
      document.body.classList.remove("busy");
      if (calm.matches) { swapIn(xhr.responseText); return; }
      document.body.classList.add("landed"); // a short flourish, then the result
      if (label) label.textContent = words.done;
      setTimeout(() => swapIn(xhr.responseText), 350);
    };
    xhr.onerror = () => {
      document.body.classList.remove("busy");
      if (button) button.disabled = false;
      if (label) label.textContent = original;
      progress(form, 0);
      let err = form.querySelector(".error");
      if (!err) { err = el("div", "error"); err.setAttribute("role", "alert"); form.prepend(err); }
      err.textContent = "The upload didn't get through. Check your connection and try again.";
    };
    xhr.send(new FormData(form));
  }

  // --- dropping files anywhere ------------------------------------------

  function dragging(e) {
    return e.dataTransfer && [...e.dataTransfer.types].includes("Files");
  }

  let dropBound = false;
  function bindDrop() {
    if (dropBound) return;
    dropBound = true;
    window.addEventListener("dragover", (e) => {
      if (!dragging(e) || !document.querySelector("form[action='/convert'] input[type=file]")) return;
      e.preventDefault();
      document.body.classList.add("dragging");
    });
    window.addEventListener("dragleave", (e) => {
      if (!e.relatedTarget) document.body.classList.remove("dragging");
    });
    window.addEventListener("drop", (e) => {
      const input = document.querySelector("form[action='/convert'] input[type=file]");
      document.body.classList.remove("dragging");
      if (!dragging(e) || !input) return;
      e.preventDefault();
      input.files = e.dataTransfer.files;
      input.dispatchEvent(new Event("change", { bubbles: true }));
    });
  }

  function init() {
    document.documentElement.classList.add("js");
    blobLinks(document);
    bindDrop();
    const form = document.querySelector("form[action='/convert']");
    if (!form) return;
    const input = form.querySelector("input[type=file]");
    const to = form.querySelector("select[name=to]");
    if (to && !form.hasAttribute("data-fixed-to") && remembered() && [...to.options].some((o) => o.value === remembered())) to.value = remembered();
    to?.addEventListener("change", () => remember(to.value));
    input?.addEventListener("change", () => detect(form, input));
    form.addEventListener("submit", (e) => submit(form, e));
    if (input && input.files.length) detect(form, input); // files kept by the browser on back/forward
  }

  init();
})();
