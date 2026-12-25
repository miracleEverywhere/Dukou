#!/usr/bin/env node
// End-to-end check in a real Chrome against a running Dukou server.
//
//   node scripts/browser-check.mjs [baseURL] [screenshotDir] [reportDir]
//
// It uses the Chrome DevTools Protocol directly (Node 24 has fetch and
// WebSocket), so there is no npm install. It checks the mobile directory
// listing, its client-side search, real H.264/AAC playback, byte-range
// seeking, and the network responses Chrome receives for the video.

import { spawn } from "node:child_process";
import { once } from "node:events";
import { existsSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";

const baseURL = (process.argv[2] || "http://127.0.0.1:8080/").replace(/\/?$/, "/");
const outDir = path.resolve(process.argv[3] || "docs/images");
const reportDir = path.resolve(process.argv[4] || "docs/verification");
const videoURL = new URL("电影/海边的一天.mp4", baseURL).href;
const chromeCandidates = [
  process.env.CHROME_PATH,
  "C:/Program Files/Google/Chrome/Application/chrome.exe",
  "C:/Program Files (x86)/Google/Chrome/Application/chrome.exe",
  "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "/usr/bin/google-chrome",
  "/usr/bin/chromium",
].filter(Boolean);
const chrome = chromeCandidates.find((p) => existsSync(p));
if (!chrome) {
  console.error("No Chrome/Edge binary found. Set CHROME_PATH.");
  process.exit(2);
}
mkdirSync(outDir, { recursive: true });
mkdirSync(reportDir, { recursive: true });

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const assert = (cond, message) => {
  if (!cond) throw new Error("ASSERT: " + message);
};

async function freePort() {
  return await new Promise((resolve, reject) => {
    const srv = net.createServer();
    srv.once("error", reject);
    srv.listen(0, "127.0.0.1", () => {
      const p = srv.address().port;
      srv.close(() => resolve(p));
    });
  });
}

class CDP {
  constructor(url) {
    this.url = url;
    this.id = 0;
    this.pending = new Map();
    this.listeners = new Map();
  }
  async open() {
    this.ws = new WebSocket(this.url);
    await new Promise((resolve, reject) => {
      this.ws.addEventListener("open", resolve, { once: true });
      this.ws.addEventListener("error", () => reject(new Error("CDP websocket failed")), { once: true });
    });
    this.ws.addEventListener("message", (ev) => {
      const msg = JSON.parse(ev.data);
      if (msg.id) {
        const p = this.pending.get(msg.id);
        if (!p) return;
        this.pending.delete(msg.id);
        if (msg.error) p.reject(new Error(msg.error.message));
        else p.resolve(msg.result);
      } else if (msg.method) {
        for (const fn of this.listeners.get(msg.method) || []) fn(msg.params);
      }
    });
  }
  send(method, params = {}) {
    const id = ++this.id;
    this.ws.send(JSON.stringify({ id, method, params }));
    return new Promise((resolve, reject) => this.pending.set(id, { resolve, reject }));
  }
  on(method, fn) {
    const arr = this.listeners.get(method) || [];
    arr.push(fn);
    this.listeners.set(method, arr);
    return () => {
      const a = this.listeners.get(method) || [];
      this.listeners.set(method, a.filter((f) => f !== fn));
    };
  }
  waitFor(method, timeout = 15000) {
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        off();
        reject(new Error(`Timed out waiting for ${method}`));
      }, timeout);
      const off = this.on(method, (params) => {
        clearTimeout(timer);
        off();
        resolve(params);
      });
    });
  }
  async eval(expression, awaitPromise = true) {
    const res = await this.send("Runtime.evaluate", { expression, awaitPromise, returnByValue: true });
    if (res.exceptionDetails) {
      throw new Error("Page JS error: " + (res.exceptionDetails.exception?.description || res.exceptionDetails.text));
    }
    return res.result.value;
  }
  async screenshot(file) {
    const res = await this.send("Page.captureScreenshot", { format: "png", fromSurface: true, captureBeyondViewport: false });
    writeFileSync(file, Buffer.from(res.data, "base64"));
  }
  close() {
    try { this.ws.close(); } catch {}
  }
}

let child;
let profile;
let cdp;
const pageErrors = [];
const report = { baseURL, videoURL, chrome };

try {
  const port = await freePort();
  profile = mkdtempSync(path.join(os.tmpdir(), "dukou-cdp-"));
  child = spawn(chrome, [
    "--headless=new",
    "--disable-gpu",
    "--hide-scrollbars",
    "--no-first-run",
    "--no-default-browser-check",
    "--autoplay-policy=no-user-gesture-required",
    "--disable-background-timer-throttling",
    `--remote-debugging-port=${port}`,
    `--user-data-dir=${profile}`,
    "about:blank",
  ], { stdio: "ignore" });

  let version;
  for (let i = 0; i < 100; i++) {
    try {
      const r = await fetch(`http://127.0.0.1:${port}/json/version`);
      if (r.ok) { version = await r.json(); break; }
    } catch {}
    await sleep(100);
  }
  if (!version) throw new Error("Chrome DevTools endpoint did not start");
  report.browser = version.Browser;

  const target = await (await fetch(`http://127.0.0.1:${port}/json/new?about:blank`, { method: "PUT" })).json();
  cdp = new CDP(target.webSocketDebuggerUrl);
  await cdp.open();
  await Promise.all([
    cdp.send("Page.enable"),
    cdp.send("Runtime.enable"),
    cdp.send("Network.enable"),
    cdp.send("DOM.enable"),
  ]);
  cdp.on("Runtime.exceptionThrown", (p) => pageErrors.push(p.exceptionDetails?.text + " " + (p.exceptionDetails?.exception?.description || "")));

  // 0. Desktop listing (kept as the README's browser view). Verify that the
  // generated make_icon logo is really loaded, not just referenced in HTML.
  await cdp.send("Emulation.setDeviceMetricsOverride", {
    width: 1280, height: 1100, deviceScaleFactor: 1, mobile: false, screenWidth: 1280, screenHeight: 1100,
  });
  let desktopLoad = cdp.waitFor("Page.loadEventFired");
  await cdp.send("Page.navigate", { url: baseURL });
  await desktopLoad;
  await sleep(150);
  const desktop = await cdp.eval(`(() => {
    const logo = document.querySelector('.brandmark');
    return {
      title: document.querySelector('h1')?.textContent,
      logoComplete: logo?.complete === true,
      logoWidth: logo?.naturalWidth || 0,
      logoHeight: logo?.naturalHeight || 0,
      logoSource: logo?.getAttribute('src') || '',
      rows: document.querySelectorAll('.file-row').length,
    };
  })()`);
  report.desktopListing = desktop;
  assert(desktop.title === "海风放映室", `unexpected desktop listing title ${desktop.title}`);
  assert(desktop.logoComplete && desktop.logoWidth === 1024 && desktop.logoHeight === 1024, `generated logo did not load: ${JSON.stringify(desktop)}`);
  assert(desktop.logoSource === "/.dukou/icon.png", `unexpected logo source ${desktop.logoSource}`);
  assert(desktop.rows === 5, `desktop listing has ${desktop.rows} rows, expected 5`);
  await cdp.screenshot(path.join(outDir, "09-browser-desktop.png"));

  // Emulate a 390 × 844 phone at 2× density.
  const metrics = { width: 390, height: 844, deviceScaleFactor: 2, mobile: true, screenWidth: 390, screenHeight: 844 };
  await cdp.send("Emulation.setDeviceMetricsOverride", metrics);
  await cdp.send("Emulation.setTouchEmulationEnabled", { enabled: true, maxTouchPoints: 5 });
  await cdp.send("Network.setUserAgentOverride", {
    userAgent: "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36",
    platform: "Linux armv81",
  });

  // 1. Mobile listing.
  const load = cdp.waitFor("Page.loadEventFired");
  await cdp.send("Page.navigate", { url: baseURL });
  await load;
  await sleep(150);
  const mobile = await cdp.eval(`(() => {
    const rows = [...document.querySelectorAll('.file-row')];
    const q = (s) => document.querySelector(s);
    return {
      innerWidth: window.innerWidth, innerHeight: window.innerHeight,
      docWidth: document.documentElement.scrollWidth, bodyWidth: document.body.scrollWidth,
      title: q('h1')?.textContent, badge: q('.badge')?.textContent.trim(),
      rows: rows.map(r => r.querySelector('.file-name')?.textContent),
      searchVisible: q('#search')?.getBoundingClientRect().width > 0,
      actionsVisible: rows.every(r => r.querySelector('.icon-btn')?.getBoundingClientRect().width > 0),
      badgeRight: q('.badge')?.getBoundingClientRect().right,
      viewport: [window.innerWidth, window.innerHeight], dpr: window.devicePixelRatio,
    };
  })()`);
  report.mobileListing = mobile;
  assert(mobile.innerWidth === 390, `emulated viewport is ${mobile.innerWidth}, expected 390`);
  assert(mobile.docWidth <= mobile.innerWidth + 1, `mobile page overflows horizontally: ${mobile.docWidth} > ${mobile.innerWidth}`);
  assert(mobile.bodyWidth <= mobile.innerWidth + 1, `mobile body overflows horizontally: ${mobile.bodyWidth}`);
  assert(mobile.title === "海风放映室", `unexpected listing title ${mobile.title}`);
  assert(mobile.rows.includes("周末片单.md") && mobile.rows.includes("电影"), "listing rows missing");
  assert(!mobile.rows.includes(".env"), "hidden file leaked into listing");
  assert(mobile.badgeRight <= mobile.innerWidth, "read-only badge clipped off viewport");
  assert(mobile.actionsVisible, "row action buttons are not visible on mobile");
  assert(pageErrors.length === 0, "page errors on load: " + pageErrors.join(" | "));
  await cdp.screenshot(path.join(outDir, "10-browser-mobile.png"));

  // 1b. The listing honours the phone's dark appearance.
  await cdp.send("Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] });
  await sleep(100);
  const dark = await cdp.eval(`(() => {
    const root = getComputedStyle(document.documentElement);
    const card = getComputedStyle(document.querySelector('.browser'));
    const title = getComputedStyle(document.querySelector('h1'));
    return { bg: root.getPropertyValue('--bg').trim(), cardBg: card.backgroundColor, titleColor: title.color, badge: document.querySelector('.badge').textContent.trim() };
  })()`);
  report.darkMode = dark;
  assert(dark.bg.toLowerCase() === "#0c201c", "dark scheme did not apply: " + JSON.stringify(dark));
  assert(dark.cardBg === "rgb(18, 44, 38)", "dark card background is wrong: " + dark.cardBg);
  await cdp.screenshot(path.join(outDir, "10b-browser-mobile-dark.png"));
  await cdp.send("Emulation.setEmulatedMedia", { features: [] });
  await sleep(80);

  // 2. Client-side search + clear button.
  const filter = await cdp.eval(`(() => {
    const s = document.querySelector('#search');
    const visible = () => [...document.querySelectorAll('.file-row')].filter(r => !r.hidden).map(r => r.querySelector('.file-name').textContent);
    s.value = '片单'; s.dispatchEvent(new Event('input', {bubbles:true}));
    const one = visible();
    const emptyShownAfterOne = !document.querySelector('#noResults').hidden;
    s.value = 'zzz-no-such-file'; s.dispatchEvent(new Event('input', {bubbles:true}));
    const none = visible();
    const noResultsShown = !document.querySelector('#noResults').hidden;
    document.querySelector('#clearSearch').click();
    const cleared = visible();
    return {one, none, noResultsShown, emptyShownAfterOne, cleared, query: s.value, noResultsAfterClear: !document.querySelector('#noResults').hidden};
  })()`);
  report.search = filter;
  assert(JSON.stringify(filter.one) === JSON.stringify(["周末片单.md"]), "search did not filter to 周末片单.md: " + JSON.stringify(filter.one));
  assert(filter.none.length === 0 && filter.noResultsShown && !filter.emptyShownAfterOne, "no-results state did not show");
  assert(filter.cleared.length === mobile.rows.length && filter.query === "" && !filter.noResultsAfterClear, "clear search did not restore rows");

  // 3. Sorting by name, descending and ascending.
  const sort = await cdp.eval(`(() => {
    const get = () => [...document.querySelectorAll('.file-row')].map(r => r.dataset.name);
    const sel = document.querySelector('#sort'); sel.value = 'name'; sel.dispatchEvent(new Event('change', {bubbles:true}));
    const asc = get();
    document.querySelector('#flip').click();
    const desc = get();
    return {asc, desc};
  })()`);
  report.sort = sort;
  assert(sort.asc.join("|") !== sort.desc.join("|"), "reverse sort did not change row order");
  assert(sort.desc[0] === "照片" && sort.asc[0] === "电影", "folders-first sorting is wrong: " + JSON.stringify(sort));

  // 4. Real video playback in a mobile-sized Chrome, via the actual file URL.
  const responses = [];
  const requests = [];
  cdp.on("Network.requestWillBeSent", (p) => {
    if (p.request.url.includes("%E6%B5%B7%E8%BE%B9") || p.request.url.includes("海边")) {
      requests.push({ url: p.request.url, range: p.request.headers?.Range || p.request.headers?.range || null });
    }
  });
  cdp.on("Network.responseReceived", (p) => {
    if (p.response.url.includes("%E6%B5%B7%E8%BE%B9") || p.response.url.includes("海边")) {
      responses.push({
        url: p.response.url, status: p.response.status, mimeType: p.response.mimeType,
        contentRange: p.response.headers?.["content-range"] || p.response.headers?.["Content-Range"] || null,
        acceptRanges: p.response.headers?.["accept-ranges"] || p.response.headers?.["Accept-Ranges"] || null,
        contentLength: p.response.headers?.["content-length"] || p.response.headers?.["Content-Length"] || null,
        fromDiskCache: p.response.fromDiskCache,
      });
    }
  });
  try {
    const videoLoad = cdp.waitFor("Page.loadEventFired", 12000);
    await cdp.send("Page.navigate", { url: videoURL });
    await videoLoad;
  } catch (e) {
    // Media documents can finish loading later than the load event in some
    // Chrome versions; the polling below is authoritative.
    report.videoLoadEvent = String(e.message);
  }
  let meta;
  for (let i = 0; i < 100; i++) {
    meta = await cdp.eval(`(() => { const v = document.querySelector('video'); return v ? {readyState:v.readyState, duration:v.duration, width:v.videoWidth, height:v.videoHeight, error:v.error ? v.error.message : null, currentSrc:v.currentSrc, paused:v.paused} : null; })()`);
    if (meta && (meta.readyState >= 2 || meta.error)) break;
    await sleep(100);
  }
  report.videoMeta = meta;
  assert(meta, "no <video> element on direct file URL");
  assert(!meta.error, "video failed to load: " + meta.error);
  assert(meta.readyState >= 2, "video did not reach HAVE_CURRENT_DATA, readyState=" + meta.readyState);
  assert(meta.width === 1280 && meta.height === 720, `decoded video is ${meta.width}x${meta.height}, expected 1280x720`);
  assert(Math.abs(meta.duration - 8) < 0.2, `unexpected video duration ${meta.duration}`);
  assert(meta.currentSrc === videoURL, `video source differs: ${meta.currentSrc}`);

  const started = await cdp.eval(`(async () => {
    const v = document.querySelector('video');
    v.muted = true;
    await v.play();
    const t0 = v.currentTime;
    await new Promise(r => setTimeout(r, 700));
    return {t0, t1:v.currentTime, paused:v.paused, readyState:v.readyState};
  })()`);
  report.playback = started;
  assert(started.t1 > started.t0 + 0.2, `playback did not advance: ${JSON.stringify(started)}`);

  // Seeking to the middle is the key reason Range support matters. Watch the
  // network and make sure Chrome receives 206 Partial Content while doing it.
  const seeked = await cdp.eval(`new Promise((resolve) => {
    const v = document.querySelector('video');
    const target = Math.min(5.8, Math.max(1, v.duration - 1.3));
    const finish = (extra) => resolve(Object.assign({target, currentTime:v.currentTime, readyState:v.readyState, seekable: v.seekable.length ? [v.seekable.start(0), v.seekable.end(0)] : [], error:v.error ? v.error.message : null}, extra));
    v.addEventListener('seeked', () => finish({event:'seeked'}), {once:true});
    v.currentTime = target;
    setTimeout(() => finish({event:'timeout'}), 6000);
  })`);
  report.seek = seeked;
  assert(seeked.event === "seeked", `seek did not finish: ${JSON.stringify(seeked)}`);
  assert(Math.abs(seeked.currentTime - seeked.target) < 0.35, `seek landed at ${seeked.currentTime}, wanted ${seeked.target}`);
  assert(seeked.error == null, "video error after seek: " + seeked.error);

  const resumed = await cdp.eval(`(async () => {
    const v = document.querySelector('video');
    v.muted = true;
    await v.play();
    const t0 = v.currentTime;
    await new Promise(r => setTimeout(r, 700));
    v.pause();
    return {t0, t1:v.currentTime, paused:v.paused, readyState:v.readyState, error:v.error ? v.error.message : null};
  })()`);
  report.resumedPlayback = resumed;
  assert(resumed.error == null && resumed.t1 > resumed.t0 + 0.15, `playback after seek did not advance: ${JSON.stringify(resumed)}`);
  await cdp.screenshot(path.join(outDir, "11-browser-video.png"));

  await sleep(200);
  report.videoRequests = requests;
  report.videoResponses = responses;
  assert(responses.length > 0, "Chrome made no network request for the video URL");
  assert(responses.some((r) => r.status === 200 || r.status === 206), "no successful response for video");
  assert(responses.every((r) => r.status < 400), "video request failed: " + JSON.stringify(responses));
  assert(responses.some((r) => (r.mimeType || "").includes("video/mp4")), "video MIME type not video/mp4: " + JSON.stringify(responses));
  assert(responses.some((r) => r.status === 206 && /bytes \d+-\d+\/\d+/.test(r.contentRange || "")), "no 206 Partial Content observed while loading/seeking the video: " + JSON.stringify(responses));
  assert(requests.some((r) => r.range), "Chrome never sent a Range header: " + JSON.stringify(requests));
  assert(pageErrors.length === 0, "uncaught page errors: " + pageErrors.join(" | "));

  report.ok = true;
  writeFileSync(path.join(reportDir, "browser-check-report.json"), JSON.stringify(report, null, 2));
  console.log("Browser check passed.");
  console.log(`  Chrome: ${report.browser}`);
  console.log(`  Mobile listing: ${mobile.innerWidth}px viewport, ${mobile.docWidth}px content width, ${mobile.rows.length} rows, no overflow`);
  console.log(`  Dark scheme: ${report.darkMode.bg} background, ${report.darkMode.cardBg} cards`);
  console.log(`  Search: ${JSON.stringify(filter.one)} -> no results -> cleared ${filter.cleared.length} rows`);
  console.log(`  Video: ${meta.width}x${meta.height}, ${meta.duration.toFixed(2)}s, played ${started.t0.toFixed(2)}s -> ${started.t1.toFixed(2)}s`);
  console.log(`  Seek: ${seeked.target.toFixed(2)}s -> ${seeked.currentTime.toFixed(2)}s (${seeked.event}); resumed to ${resumed.t1.toFixed(2)}s`);
  console.log(`  Network: ${responses.map((r) => r.status + " " + (r.contentRange || "")).join("; ")}`);
  console.log(`  Screenshots: ${path.relative(process.cwd(), outDir)}`);
} catch (err) {
  report.ok = false;
  report.error = err.stack || String(err);
  try { writeFileSync(path.join(reportDir, "browser-check-report.json"), JSON.stringify(report, null, 2)); } catch {}
  console.error(err.stack || err);
  process.exitCode = 1;
} finally {
  if (cdp) cdp.close();
  if (child) {
    try { child.kill(); } catch {}
    try { await once(child, "exit"); } catch {}
  }
  if (profile) {
    try { rmSync(profile, { recursive: true, force: true, maxRetries: 4, retryDelay: 150 }); } catch {}
  }
}
