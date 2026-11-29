// Live updates in a real browser (W-WY2B, R-SK68, D-GQQK): a scratch hub with a dozen tabs of it
// open in one headless Chrome. It checks that the browser holds one event stream, that every
// tab updates live, that typing, the cursor, the selection and focus survive updates, that boxes
// ticked for a purge stay ticked, that the chat keeps its draft and images, that closing the tab
// holding the stream and restarting the hub don't stop the updates, and it times page loads and
// clicks with one tab and with twelve.
//
// Usage: node scripts/e2e_tabs.mjs [--chrome PATH] [--keep]
// Needs Go (to build imgr) and Chrome or Edge. Starts no Claude run that does anything: the hub
// is given a claude command that doesn't exist. Uses its own data folder, project and browser
// profile under the temp folder, and port 7471.

import {spawn, execFileSync} from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import {fileURLToPath} from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
const opt = (k, d) => { const i = args.indexOf(k); return i >= 0 ? args[i + 1] : d; };
const PORT = 7471, BASE = `http://127.0.0.1:${PORT}`;
const WORK = path.join(os.tmpdir(), "intent-mgr-e2e-tabs");
const CHROME = opt("--chrome", [
  "C:/Program Files/Google/Chrome/Application/chrome.exe",
  "C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe",
  "/usr/bin/google-chrome", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
].find((p) => fs.existsSync(p)));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const results = [];
let failed = 0;
function check(name, ok, detail) {
  results.push({name, ok: !!ok, detail});
  if (!ok) failed++;
  console.log(`${ok ? "ok  " : "FAIL"} ${name}${detail !== undefined ? ": " + (typeof detail === "string" ? detail : JSON.stringify(detail)) : ""}`);
}

// ---- The scratch hub.
fs.rmSync(WORK, {recursive: true, force: true});
const HOME = path.join(WORK, "home"), PROJ = path.join(WORK, "demo"), PROFILE = path.join(WORK, "chrome");
for (const d of [HOME, PROJ, PROFILE]) fs.mkdirSync(d, {recursive: true});
const EXE = path.join(WORK, process.platform === "win32" ? "imgr.exe" : "imgr");
execFileSync("go", ["build", "-o", EXE, "./cmd/imgr"], {cwd: ROOT, stdio: "inherit"});
const at = "2026-11-01T10:00:00Z";
const item = (id, title, status, extra) => ({ID: id, Project: "P-1", Title: title, Goal: "A goal.", Checks: "- it works", Model: "",
  Cites: [], Status: status, CreatedAt: at, ApprovedAt: status === "proposed" ? "" : at, EndedAt: "", ...extra});
fs.writeFileSync(path.join(HOME, "state.json"), JSON.stringify({
  Seq: {Q: 1, W: 0},
  Settings: {},
  Projects: [{ID: "P-1", Name: "demo", Path: PROJ, AddedAt: at}],
  Items: [
    item("W-ASKS", "Asks a question", "parked", {Worker: "amber-heron"}),
    item("W-HELD", "Held for you", "held", {HoldReason: "It needs a word from you."}),
    item("W-PROP", "Waits for approval", "proposed"),
    item("W-OLD1", "Long done", "stopped", {EndedAt: "2026-11-02T10:00:00Z"}),
    item("W-OLD2", "Also long done", "stopped", {EndedAt: "2026-11-03T10:00:00Z"}),
  ],
  Questions: [{ID: "Q-1", Item: "W-ASKS", Worker: "amber-heron", Run: "", Text: "Which way should it go?", Recommendation: "", AskedAt: at}],
}, null, 1));

let hub = null, TOKEN = "", LINK = "";
async function startHub() {
  hub = spawn(EXE, ["serve", "--port", String(PORT), "--claude", path.join(WORK, "no-claude-here")],
    {env: {...process.env, IMGR_HOME: HOME}, stdio: ["ignore", "pipe", "pipe"]});
  let out = "";
  hub.stdout.on("data", (d) => { out += d; });
  hub.stderr.on("data", (d) => { out += d; });
  for (let i = 0; i < 100 && !/Owner token[^\n]*\n\s*(\S+)/.test(out); i++) await sleep(100);
  const m = /Owner token[^\n]*\n\s*(\S+)/.exec(out), l = /act as the owner[^\n]*\n\s*(\S+)/.exec(out);
  if (!m) throw new Error("the hub didn't start:\n" + out);
  TOKEN = m[1];
  LINK = l[1];
}
function stopHub() { if (hub) { hub.kill(); hub = null; } } // by the process we started, never by name
async function api(method, p, body) {
  const r = await fetch(BASE + p, {method, headers: {Authorization: "Bearer " + TOKEN, "Content-Type": "application/json"}, body: body ? JSON.stringify(body) : undefined});
  return {status: r.status, body: await r.json().catch(() => ({}))};
}
async function streams() { return (await (await fetch(BASE + "/ui/version")).json()).streams; }

// ---- Chrome over the DevTools protocol.
let ws, seq = 0;
const pending = new Map(), waiters = [], pageErrors = [];
async function startChrome() {
  const chrome = spawn(CHROME, ["--headless=new", "--remote-debugging-port=0", `--user-data-dir=${PROFILE}`, "--no-first-run",
    "--no-default-browser-check", "--window-size=1600,1000", "--disable-background-timer-throttling", "--disable-renderer-backgrounding", "about:blank"], {stdio: "ignore"});
  const portFile = path.join(PROFILE, "DevToolsActivePort");
  for (let i = 0; i < 100 && !fs.existsSync(portFile); i++) await sleep(100);
  const [port, wsPath] = fs.readFileSync(portFile, "utf8").split("\n");
  ws = new WebSocket(`ws://127.0.0.1:${port}${wsPath}`);
  await new Promise((r, j) => { ws.onopen = r; ws.onerror = j; });
  ws.onmessage = (e) => {
    const m = JSON.parse(e.data);
    if (m.id && pending.has(m.id)) { const {res, rej} = pending.get(m.id); pending.delete(m.id); m.error ? rej(new Error(m.error.message)) : res(m.result); return; }
    if (m.method === "Runtime.exceptionThrown") pageErrors.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
    for (const w of waiters.slice()) if (w.method === m.method && (!w.session || w.session === m.sessionId)) { waiters.splice(waiters.indexOf(w), 1); w.res(m.params); }
  };
  return chrome;
}
function send(method, params = {}, sessionId) {
  const id = ++seq;
  ws.send(JSON.stringify({id, method, params, sessionId}));
  return new Promise((res, rej) => pending.set(id, {res, rej}));
}
function once(method, session) { return new Promise((res) => waiters.push({method, session, res})); }
class Tab {
  // open opens url in a tab of its own window, so every tab is visible (a hidden tab catches up
  // when it is shown, rather than as each change happens; checked on its own below).
  static async open(url, background, context, before) {
    const {targetId} = await send("Target.createTarget", background ? {url: "about:blank", background: true}
      : {url: "about:blank", newWindow: true, width: 1600, height: 1000, browserContextId: context});
    const {sessionId} = await send("Target.attachToTarget", {targetId, flatten: true});
    const t = new Tab(targetId, sessionId);
    await send("Page.enable", {}, sessionId);
    await send("Runtime.enable", {}, sessionId);
    if (before) await send("Page.addScriptToEvaluateOnNewDocument", {source: before}, sessionId);
    await t.go(url);
    return t;
  }
  constructor(targetId, session) { this.targetId = targetId; this.session = session; }
  async go(url) {
    const loaded = once("Page.loadEventFired", this.session);
    const t0 = performance.now();
    await send("Page.navigate", {url}, this.session);
    await loaded;
    return performance.now() - t0;
  }
  async eval(expr) {
    const r = await send("Runtime.evaluate", {expression: expr, returnByValue: true, awaitPromise: true}, this.session);
    if (r.exceptionDetails) throw new Error(expr + ": " + JSON.stringify(r.exceptionDetails.exception?.description || r.exceptionDetails.text));
    return r.result.value;
  }
  // until waits for expr to be true in the tab: the test asking, not the page.
  async until(expr, ms = 3000) {
    const t0 = performance.now();
    while (performance.now() - t0 < ms) { if (await this.eval(expr).catch(() => false)) return performance.now() - t0; await sleep(25); }
    return -1;
  }
  async front() { await send("Page.bringToFront", {}, this.session); }
  async close() { await send("Target.closeTarget", {targetId: this.targetId}); }
}
const median = (a) => { const s = [...a].sort((x, y) => x - y); return s[Math.floor(s.length / 2)]; };

// timings: page loads (a full navigation) and clicks (a link in the right half, until its page shows).
async function timings(tab, n = 7) {
  const loads = [], clicks = [];
  for (let i = 0; i < n; i++) {
    loads.push(await tab.go(BASE + "/projects"));
    const t0 = performance.now();
    await tab.eval(`document.querySelector('#tabs a[href="/digest"]').click()`);
    if (await tab.until(`document.querySelector("#main h1") && document.querySelector("#main h1").textContent.indexOf("Decided") === 0`, 5000) < 0) clicks.push(5000);
    else clicks.push(performance.now() - t0);
  }
  return {load: median(loads), click: median(clicks)};
}

let chrome;
try {
  await startHub();
  chrome = await startChrome();
  const t1 = await Tab.open(LINK); // the owner's link: this browser gets the owner's cookie
  await t1.go(BASE + "/");
  await sleep(500);
  const one = await timings(t1);
  await t1.go(BASE + "/");
  check("one tab: page load and click (ms, median)", true, one);

  // ---- A dozen tabs.
  const pages = ["/", "/projects", "/storage", "/items/W-HELD", "/digest", "/items/W-PROP", "/", "/projects", "/storage", "/items/W-HELD", "/"];
  const tabs = [t1];
  for (const p of pages) tabs.push(await Tab.open(BASE + p));
  await sleep(1500);
  check("twelve tabs open", tabs.length === 12, tabs.length);
  check("the browser holds one event stream to the hub", (await streams()) === 1, await streams());
  const leaders = [];
  for (const t of tabs) if (await t.eval("window.imgrStream.leading()")) leaders.push(t);
  check("one tab holds it", leaders.length === 1, leaders.length);
  const twelve = await timings(t1);
  await t1.go(BASE + "/");
  await sleep(300);
  const slow = (a, b) => b > Math.max(a * 1.5, a + 50);
  check("twelve tabs: page loads as fast as with one", !slow(one.load, twelve.load), {one: one.load, twelve: twelve.load});
  check("twelve tabs: clicks as fast as with one", !slow(one.click, twelve.click), {one: one.click, twelve: twelve.click});
  // And while changes keep arriving, every tab fetching its page for each.
  let going = true;
  const churn = (async () => { for (let i = 0; going; i++) { await api("POST", "/v1/chat", {project: "demo", text: "churn " + i}); await sleep(250); } })();
  const busy = await timings(t1);
  going = false;
  await churn;
  check("twelve tabs, with a change every quarter second: as fast as one idle tab", !slow(one.load, busy.load) && !slow(one.click, busy.click), {one, busy});

  // ---- A change made elsewhere shows on every tab within about a second, without polling.
  const polls = await t1.eval(`String(document.documentElement.outerHTML.indexOf("setInterval") < 0 && !document.getElementById("stale"))`);
  check("no page polls, and there is no \"Updated. Show it\"", polls === "true");
  const hidden = await Promise.all(tabs.map((t) => t.eval("document.hidden")));
  check("every tab is visible, each in its own window", hidden.every((h) => !h), hidden);
  await api("POST", "/v1/chat", {project: "demo", text: "Hello from elsewhere"});
  const lat = await Promise.all(tabs.map((t) => t.until(`document.getElementById("chat").textContent.indexOf("Hello from elsewhere") >= 0`, 4000)));
  check("a chat message shows on all twelve tabs within about a second", lat.every((x) => x >= 0 && x < 1200), lat.map(Math.round));
  const itemTab = tabs[6];
  await api("POST", "/v1/items/W-PROP/approve");
  const st = await itemTab.until(`document.querySelector("#main h1 .st").textContent.trim() !== "proposed"`, 4000);
  check("an item's status changing shows on its page within about a second", st >= 0 && st < 1200, Math.round(st));
  await api("POST", "/v1/stop", {state: ["on"]});
  const hdr = await Promise.all(tabs.map((t) => t.until(`document.getElementById("stop-icon").classList.contains("on")`, 4000)));
  check("the header's stop toggle follows on every tab", hdr.every((x) => x >= 0 && x < 1200), hdr.map(Math.round));
  await api("POST", "/v1/stop", {state: ["off"]});
  // A tab in the background catches up as soon as it is shown.
  const bg = await Tab.open(BASE + "/items/W-HELD", true);
  await sleep(300);
  const bgHidden = await bg.eval("document.hidden");
  await api("POST", "/v1/chat", {project: "demo", text: "While it was in the background"});
  await sleep(800);
  const notYet = await bg.eval(`document.getElementById("chat").textContent.indexOf("While it was in the background") < 0`);
  await bg.front();
  const shown = await bg.until(`document.getElementById("chat").textContent.indexOf("While it was in the background") >= 0`, 3000);
  check("a background tab doesn't fetch while hidden, and catches up when shown", bgHidden && notYet && shown >= 0 && shown < 500, {hidden: bgHidden, waited: notYet, ms: Math.round(shown)});
  await bg.close();

  // ---- Typing an answer while updates arrive.
  const home = tabs[1];
  await home.front();
  await home.eval(`(function () { var t = document.querySelector('form[action="/ui/questions/Q-1/answer"] textarea'); t.focus(); return true; })()`);
  await send("Input.insertText", {text: "My answer, half written"}, home.session);
  await home.eval(`(function () { var t = document.activeElement; t.setSelectionRange(3, 9); return true; })()`);
  const typed = `(function () { var t = document.querySelector('form[action="/ui/questions/Q-1/answer"] textarea'); return JSON.stringify([t && t.value, t && t.selectionStart, t && t.selectionEnd, document.activeElement === t]); })()`;
  const before = await home.eval(typed);
  for (let i = 0; i < 4; i++) {
    await api("POST", "/v1/settings", {retain_days: String(80 + i)});
    await api("POST", "/v1/stop", {state: [i % 2 ? "off" : "on"]});
    await api("POST", "/v1/chat", {project: "demo", text: "update " + i});
    await sleep(300);
  }
  await api("POST", "/v1/stop", {state: ["off"]});
  await sleep(500);
  check("typing an answer: text, cursor, selection and focus stay through updates", (await home.eval(typed)) === before, {before, after: await home.eval(typed)});
  const inbox = await api("GET", "/v1/inbox");
  check("nothing was submitted", JSON.stringify(inbox.body).indexOf("Q-1") >= 0, inbox.body.result);
  // The question goes away (its item stopped elsewhere): a notice says so, and the text stays.
  await api("POST", "/v1/items/W-ASKS/stop");
  const gone = await home.until(`(function () { var f = document.querySelector('form[action="/ui/questions/Q-1/answer"]'); return !!f && !!f.nextSibling && f.nextSibling.hasAttribute && f.nextSibling.hasAttribute("data-imgr-notice"); })()`, 3000);
  check("a form whose question went away gets a notice beside it", gone >= 0);
  check("and the typed text, cursor and focus are still there", (await home.eval(typed)) === before, await home.eval(typed));
  // Let go of it (the text cleared, the focus moved): the page shows what changed.
  await home.eval(`(function () { var t = document.activeElement; t.value = ""; t.dispatchEvent(new Event("input", {bubbles: true})); t.blur(); return true; })()`);
  const cleared = await home.until(`!document.querySelector('form[action="/ui/questions/Q-1/answer"]') && !document.querySelector("[data-imgr-notice]")`, 3000);
  check("once let go, the form goes and the page catches up", cleared >= 0);

  // A reply on an item's page, while the item itself changes: no notice, nothing lost.
  const held = tabs[4];
  await held.front();
  await held.eval(`document.querySelector('form[action="/ui/items/W-HELD/reply"] textarea').focus()`);
  await send("Input.insertText", {text: "Go on like this"}, held.session);
  await held.eval(`document.activeElement.setSelectionRange(2, 2)`);
  const reply = `(function () { var t = document.querySelector('form[action="/ui/items/W-HELD/reply"] textarea'); return JSON.stringify([t.value, t.selectionStart, t.selectionEnd, document.activeElement === t]); })()`;
  const rb = await held.eval(reply);
  await api("POST", "/v1/items/W-HELD/model", {model: "haiku"});
  const modelShown = await held.until(`document.querySelector('form[action="/ui/items/W-HELD/model"] input[name=model]').value === "haiku"`, 3000);
  check("the item's page updates around the reply being typed", modelShown >= 0 && modelShown < 1200, Math.round(modelShown));
  check("typing a reply: text, cursor and focus stay", (await held.eval(reply)) === rb, {rb, after: await held.eval(reply)});

  // A form whose thing changes while it is being typed in: a notice, and nothing lost.
  const proj = tabs[2];
  await proj.front();
  await proj.eval(`document.querySelector('form[action="/ui/settings"] input[name=retain_days]').focus()`);
  await send("Input.insertText", {text: "45"}, proj.session);
  const sv = `(function () { var t = document.querySelector('form[action="/ui/settings"] input[name=retain_days]'); return JSON.stringify([t.value, t.selectionStart, document.activeElement === t]); })()`;
  const sb = await proj.eval(sv);
  await api("POST", "/v1/settings", {retain_days: "61"}); // the form's "(now 61)" changes under it
  const changedNote = await proj.until(`(function () { var f = document.querySelector('form[action="/ui/settings"]'); return !!f.nextSibling && f.nextSibling.hasAttribute && f.nextSibling.hasAttribute("data-imgr-notice"); })()`, 3000);
  check("a form whose thing changed while typed in gets a notice, and keeps the text and focus", changedNote >= 0 && (await proj.eval(sv)) === sb, {ms: Math.round(changedNote), before: sb, after: await proj.eval(sv)});
  const kept = await api("POST", "/v1/settings", {});
  check("and nothing was submitted", /61/.test(kept.body.result || "") && !/45/.test(kept.body.result || ""), kept.body.result);
  await proj.eval(`(function () { var t = document.activeElement; t.value = ""; t.dispatchEvent(new Event("input", {bubbles: true})); t.blur(); return true; })()`);
  const caught = await proj.until(`!document.querySelector("[data-imgr-notice]") && document.querySelector('form[action="/ui/settings"]').textContent.indexOf("now 61") >= 0`, 3000);
  check("once let go, the form shows the change", caught >= 0, await proj.eval(`JSON.stringify([!!document.querySelector("[data-imgr-notice]"), document.activeElement.tagName, document.querySelector('form[action="/ui/settings"]').textContent.indexOf("now 61")])`));

  // ---- Boxes ticked for a purge.
  const storage = tabs[3];
  await storage.front();
  await storage.eval(`(function () { var bs = document.querySelectorAll('#purge-sel input[name=entry]'); bs[0].click(); return bs.length; })()`);
  const ticked = `JSON.stringify(Array.prototype.map.call(document.querySelectorAll('#purge-sel input[name=entry]'), function (b) { return b.value + ":" + b.checked; }))`;
  const tb = await storage.eval(ticked);
  for (let i = 0; i < 3; i++) { await api("POST", "/v1/chat", {project: "demo", text: "more " + i}); await sleep(400); }
  check("boxes ticked for a purge stay ticked through updates", (await storage.eval(ticked)) === tb && tb.indexOf(":true") >= 0, {before: tb, after: await storage.eval(ticked)});

  // ---- The chat keeps its draft and attached images.
  await t1.front();
  await t1.eval(`(function () {
    var t = document.getElementById("chattext"); t.focus(); t.value = "A draft for the steward";
    var png = Uint8Array.from(atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="), function (c) { return c.charCodeAt(0); });
    var dt = new DataTransfer(); dt.items.add(new File([png], "dot.png", {type: "image/png"}));
    t.dispatchEvent(new ClipboardEvent("paste", {clipboardData: dt, bubbles: true, cancelable: true}));
    return document.querySelectorAll("#attached img").length; })()`);
  await api("POST", "/v1/chat", {project: "demo", text: "While you draft"});
  await t1.until(`document.getElementById("chat").textContent.indexOf("While you draft") >= 0`, 3000);
  await sleep(300);
  const draft = await t1.eval(`JSON.stringify([document.getElementById("chattext").value, document.querySelectorAll("#attached img").length])`);
  check("the chat keeps its draft and attached image through updates", draft === JSON.stringify(["A draft for the steward", 1]), draft);
  await t1.eval(`(function () { document.getElementById("chattext").value = ""; return true; })()`);

  // ---- Closing the tab that holds the stream.
  const leader = leaders[0];
  await leader.close();
  const rest = tabs.filter((t) => t !== leader);
  await sleep(1000);
  let lead2 = 0;
  for (const t of rest) if (await t.eval("window.imgrStream.leading()")) lead2++;
  check("closing the tab holding the stream: another tab takes it", lead2 === 1 && (await streams()) === 1, {holders: lead2, streams: await streams()});
  await api("POST", "/v1/chat", {project: "demo", text: "After the holder closed"});
  const lat2 = await Promise.all(rest.map((t) => t.until(`document.getElementById("chat").textContent.indexOf("After the holder closed") >= 0`, 4000)));
  check("and every other tab still updates", lat2.every((x) => x >= 0 && x < 1500), lat2.map(Math.round));

  // ---- The hub restarts, with a change made while it was down.
  stopHub();
  await sleep(1500);
  const sj = path.join(HOME, "state.json"), s = JSON.parse(fs.readFileSync(sj, "utf8"));
  s.Items.find((i) => i.ID === "W-HELD").Title = "Renamed while the hub was down";
  fs.writeFileSync(sj, JSON.stringify(s, null, 1));
  await startHub();
  const back = await Promise.all(rest.map((t) => t.until(`document.body.textContent.indexOf("Renamed while the hub was down") >= 0 || location.pathname === "/digest" || location.pathname === "/storage" || location.pathname === "/projects" || location.pathname === "/items/W-PROP"`, 8000)));
  const shows = await Promise.all(rest.map((t) => t.eval(`location.pathname === "/" || location.pathname === "/items/W-HELD" ? document.body.textContent.indexOf("Renamed while the hub was down") >= 0 : true`)));
  check("after the hub restarts, open tabs reconnect and show what changed meanwhile", back.every((x) => x >= 0) && shows.every(Boolean), {back: back.map(Math.round), shows});
  await api("POST", "/v1/chat", {project: "demo", text: "After the restart"});
  const lat3 = await Promise.all(rest.map((t) => t.until(`document.getElementById("chat").textContent.indexOf("After the restart") >= 0`, 4000)));
  check("and keep updating, on one stream", lat3.every((x) => x >= 0 && x < 1500) && (await streams()) === 1, {ms: lat3.map(Math.round), streams: await streams()});

  const none = await Promise.all(rest.map((t) => t.eval(`document.body.textContent.indexOf("Show it") < 0`)));
  check("\"Updated. Show it\" never appeared", none.every(Boolean));
  check("no script error on any page", pageErrors.length === 0, pageErrors.slice(0, 5));

  // ---- A browser that can't share the stream (no Web Locks): each tab holds its own, and past a
  // few the pages say to close some, rather than stalling silently.
  const {browserContextId} = await send("Target.createBrowserContext");
  const solo = [];
  for (let i = 0; i < 5; i++) solo.push(await Tab.open(BASE + "/digest", false, browserContextId, "delete Navigator.prototype.locks;"));
  const warned = await solo[0].until(`!!document.getElementById("too-many-tabs")`, 5000);
  check("without a shared stream, five tabs warn the owner to close some", warned >= 0, {streams: await streams()});
  await send("Target.disposeBrowserContext", {browserContextId});
} catch (e) {
  check("the run", false, String(e && e.stack || e));
} finally {
  try { ws && ws.close(); } catch (e) {}
  if (chrome) chrome.kill();
  stopHub();
  console.log(`\n${results.length - failed} of ${results.length} checks passed.`);
  if (!args.includes("--keep")) { await sleep(500); try { fs.rmSync(WORK, {recursive: true, force: true}); } catch (e) {} }
  process.exit(failed ? 1 : 0);
}
