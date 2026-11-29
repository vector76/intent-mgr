// The inbox's sections in a real browser (W-MG0P, R-ZYGD): a scratch hub with one question, two
// proposals and one decision made on the owner's behalf, in headless Chrome. It checks the
// sections drawn and their order, that a collapsed section keeps its count and stays collapsed
// across a reload, a live update and a new item arriving in it, that typing isn't disturbed, that
// a decision can be confirmed from its section, and that the panel has no Decided for you tab.
//
// Usage: node scripts/e2e_inbox.mjs [--chrome PATH] [--keep]
// Needs Go (to build imgr) and Chrome or Edge. Starts no Claude run that does anything: the hub
// is given a claude command that doesn't exist. Uses its own data folder, project and browser
// profile under the temp folder, and port 7472. The hub and Chrome plumbing is e2e_tabs.mjs's.

import {spawn, execFileSync} from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import {fileURLToPath} from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
const opt = (k, d) => { const i = args.indexOf(k); return i >= 0 ? args[i + 1] : d; };
const PORT = 7472, BASE = `http://127.0.0.1:${PORT}`;
const WORK = path.join(os.tmpdir(), "intent-mgr-e2e-inbox");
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
  Seq: {Q: 1, W: 0, PD: 1},
  Settings: {},
  Projects: [{ID: "P-1", Name: "demo", Path: PROJ, AddedAt: at}],
  Items: [
    item("W-ASKS", "Asks a question", "parked", {Worker: "amber-heron"}),
    item("W-PRO1", "First proposal", "proposed"),
    item("W-PRO2", "Second proposal", "proposed"),
    item("W-DECI", "Decided something", "stopped", {EndedAt: at}),
  ],
  Questions: [{ID: "Q-1", Item: "W-ASKS", Worker: "amber-heron", Run: "", Text: "Which way should it go?", Recommendation: "", AskedAt: at}],
  Decisions: [{ID: "PD-1", Item: "W-DECI", Worker: "brisk-owl", Text: "Chose JSON.", Status: "unconfirmed", At: at}],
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

// What the inbox shows: each section drawn, in order, with its header and whether it is open.
const SECTIONS = `JSON.stringify(Array.prototype.map.call(document.querySelectorAll("#main details.sec"), function (d) {
  return [d.getAttribute("data-sec"), d.querySelector("summary").textContent.trim(), d.open]; }))`;
const sections = async (t) => JSON.parse(await t.eval(SECTIONS));
const visible = (sel) => `(function () { var e = document.querySelector(${JSON.stringify(sel)}); return !!e && e.checkVisibility(); })()`;
const opens = (s) => JSON.stringify(s.map((x) => x[2]));

let chrome;
try {
  await startHub();
  chrome = await startChrome();
  const t = await Tab.open(LINK); // the owner's link: this browser gets the owner's cookie
  await t.go(BASE + "/");
  await sleep(500);

  const tabs = await t.eval(`JSON.stringify(Array.prototype.map.call(document.querySelectorAll("#tabs a:not(.tab-steward)"), function (a) { return a.textContent.trim(); }))`);
  check("the panel has two tabs, Inbox & work and Projects & settings", tabs === JSON.stringify(["Inbox & work", "Projects & settings"]), tabs);
  check("the inbox shows Questions (1), Proposals to approve (2), Decided for you (1), in that order, all open",
    JSON.stringify(await sections(t)) === JSON.stringify([["questions", "Questions (1)", true], ["proposed", "Proposals to approve (2)", true], ["decided", "Decided for you (1)", true]]),
    await sections(t));

  // ---- Collapsing a section.
  await t.eval(`document.querySelector('#sec-proposed > summary').click()`);
  await sleep(100);
  let s = await sections(t);
  check("collapsing Proposals to approve hides its items and still shows its count",
    JSON.stringify(s[1]) === JSON.stringify(["proposed", "Proposals to approve (2)", false]) && !(await t.eval(visible('form[action="/ui/items/W-PRO1/approve"]'))), s);
  await t.go(BASE + "/");
  await sleep(300);
  s = await sections(t);
  check("after a reload it is still collapsed, and the others open", opens(s) === "[true,false,true]", s);

  // ---- A live update while typing an answer: the text and focus stay, and so does the collapse.
  await t.eval(`document.querySelector('form[action="/ui/questions/Q-1/answer"] textarea').focus()`);
  await send("Input.insertText", {text: "Go left"}, t.session);
  const typed = `(function () { var a = document.querySelector('form[action="/ui/questions/Q-1/answer"] textarea'); return JSON.stringify([a.value, document.activeElement === a]); })()`;
  const before = await t.eval(typed);
  await api("POST", "/v1/chat", {project: "demo", text: "A change elsewhere"});
  await t.until(`document.getElementById("chat").textContent.indexOf("A change elsewhere") >= 0`, 3000);
  await sleep(300);
  s = await sections(t);
  check("a live update keeps the typing, the focus and the collapsed section", (await t.eval(typed)) === before && opens(s) === "[true,false,true]", {before, after: await t.eval(typed), s});
  await t.eval(`(function () { var a = document.activeElement; a.value = ""; a.blur(); return true; })()`);

  // ---- The steward proposes another item while it is collapsed: written into the hub's state
  // while the hub is down, so the open page catches up live when it comes back, without a reload.
  await t.eval(`window.notReloaded = true`);
  stopHub();
  await sleep(1500);
  const sj = path.join(HOME, "state.json"), st = JSON.parse(fs.readFileSync(sj, "utf8"));
  st.Items.push(item("W-PRO3", "Third proposal", "proposed"));
  fs.writeFileSync(sj, JSON.stringify(st, null, 1));
  await startHub();
  const got3 = await t.until(`document.querySelector("#sec-proposed > summary").textContent.trim() === "Proposals to approve (3)"`, 8000);
  s = await sections(t);
  check("a new proposal arrives: the section stays collapsed and its header shows 3, without a reload",
    got3 >= 0 && JSON.stringify(s[1]) === JSON.stringify(["proposed", "Proposals to approve (3)", false]) && (await t.eval("window.notReloaded === true")), s);

  // The restarted hub has a new owner token: the owner's link again, then back to the inbox.
  await t.go(LINK);
  await t.go(BASE + "/");
  await sleep(300);

  // ---- Confirming the decision from its section.
  await t.eval(`document.querySelector('form[action="/ui/decisions/PD-1/confirm"] button').click()`);
  const gone = await t.until(`!document.getElementById("sec-decided")`, 4000);
  s = await sections(t);
  const flash = await t.eval(`(document.querySelector("#main .flash") || {}).textContent || ""`);
  check("confirming the decision from Decided for you takes the section away", gone >= 0 && s.map((x) => x[0]).join(" ") === "questions proposed", {s, flash});
  check("the proposals stay collapsed", !!s[1] && s[1][2] === false, s);
  const conf = await api("GET", "/v1/digest");
  check("and the hub has it confirmed", !/PD-1/.test(conf.body.result || ""), conf.body.result);

  // ---- Opening the section again; approving from it.
  await t.eval(`document.querySelector('#sec-proposed > summary').click()`);
  await sleep(100);
  check("opening it again shows its items", await t.eval(visible('form[action="/ui/items/W-PRO1/approve"]')));
  await t.go(BASE + "/");
  await sleep(300);
  check("and it stays open after a reload", (await sections(t))[1][2] === true, await sections(t));
  await t.eval(`document.querySelector('form[action="/ui/items/W-PRO1/approve"] button').click()`);
  const approved = await t.until(`!document.querySelector('form[action="/ui/items/W-PRO1/approve"]')`, 4000);
  check("approving checks works from its section", approved >= 0 && (await t.eval(`document.querySelector("#sec-proposed > summary").textContent.trim()`)) === "Proposals to approve (2)",
    await sections(t));

  // ---- Answering the question from its section.
  await t.eval(`(function () { var f = document.querySelector('form[action="/ui/questions/Q-1/answer"]'); f.querySelector("textarea").value = "Go left."; f.querySelector("button").click(); return true; })()`);
  const answered = await t.until(`!document.getElementById("sec-questions")`, 4000);
  check("answering the question works from its section, and the section goes", answered >= 0, await sections(t));

  // ---- An old /digest link.
  await t.go(BASE + "/digest");
  check("an old /digest link shows the inbox", await t.eval(`document.querySelector("#main h1").textContent === "Inbox" && !!document.getElementById("sec-proposed")`));
  check("no script error on any page", pageErrors.length === 0, pageErrors.slice(0, 5));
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
