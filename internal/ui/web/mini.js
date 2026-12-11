"use strict";
// Compact view (/mini): the Windows tray window, the counterpart of the macOS
// menu bar popover (macos-app/Sources/Views.swift) with the same layout:
// header, network card, stat tiles, the two tabs, the footer. In a plain
// `autodpi ui` it works too, without the tray actions (GET /api/tray lists
// the ones this server has). The shared helpers are in common.js, loaded
// first.
const WIN = /Win/.test(navigator.platform);

const setGlyph = (id, sym) => $(id).setAttribute("href", "#" + sym);

// States: class, title and badge glyph; the colors are in style.css (the
// AppState colors of the macOS app).
const STATES = {
  active: ["st-active", T("Aktif", "Active"), "st-active"],
  starting: ["st-starting", T("Başlıyor", "Starting"), "st-half"],
  standby: ["st-standby", T("Beklemede", "Standby"), "st-half"],
  paused: ["st-paused", T("Duraklatıldı", "Paused"), "st-paused"],
  offline: ["st-offline", T("Çevrimdışı", "Offline"), "st-offline"],
  error: ["st-error", T("Hata", "Error"), "st-error"],
  unreachable: ["st-unreachable", T("Ulaşılamıyor", "Unreachable"), "st-unreachable"],
};

const nf = new Intl.NumberFormat(LOC);
const num = (v) => nf.format(v || 0);
const clock = new Intl.DateTimeFormat(LOC, { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
const dateTime = new Intl.DateTimeFormat(LOC, { dateStyle: "medium", timeStyle: "short" });
const rtf = new Intl.RelativeTimeFormat(LOC, { style: "short", numeric: "always" });
// ago says "3 hr. ago" the way the macOS app's RelativeDateTimeFormatter does.
function ago(d) {
  const s = (Date.now() - d.getTime()) / 1000;
  if (s < 60) return T("az önce", "just now");
  const units = [["year", 31536000], ["month", 2592000], ["week", 604800], ["day", 86400], ["hour", 3600], ["minute", 60]];
  for (const [u, n] of units) if (s >= n) return rtf.format(-Math.round(s / n), u);
  return "";
}
const sourceLabel = (s) => (s === "auto" ? T("Otomatik", "Automatic") : s === "manual" ? T("Elle", "Manual") : s || "—");

let tray = [];
let paused = false;
let st = "";
let busy = false;
let canStart = false; // this window can start the service (the tray app, or an installed service)
let setup = null; // what the hosting app says it can set up (the Windows window): {setup, installed, folder, report}
let working = ""; // a setup action under way, as the user is told
let workingAct = ""; // and which one
let query = "";
let logEntries = [];
let listEntries = null; // null: no list for this network yet

// The five-minute trial: when it ends, and whether one ended while this
// window looked on (the window then says so instead of going back to "not
// installed" without a word).
let trialEnd = 0;
let trialOver = false;
let trialTick = 0;
// The emergency brake was pulled (the tray app remembers it for a window
// opened later): the "not running" card says so until the service answers
// again.
let braked = false;
// A trial was just started: the service takes a few seconds to answer, and
// meanwhile the window must not offer Install and the trial again.
let trialStarting = 0;
function renderTrial() {
  const left = Math.max(0, Math.round((trialEnd - Date.now()) / 1000));
  $("trialcard").hidden = !trialEnd;
  if (!trialEnd) { clearInterval(trialTick); trialTick = 0; return; }
  $("trialleft").textContent = T(Math.floor(left / 60) + " dk " + String(left % 60).padStart(2, "0") + " sn kaldı", Math.floor(left / 60) + ":" + String(left % 60).padStart(2, "0") + " left");
  if (!trialTick) trialTick = setInterval(renderTrial, 1000);
  $("trialbtns").hidden = !tray.includes("trial-stop");
  $("trialinstall").disabled = $("trialstop").disabled = !!working;
}

let msgTimer = 0;
let reportShown = false;
// holdMsg keeps the message up for ms instead of the usual few seconds.
function holdMsg(ms) {
  clearTimeout(msgTimer);
  msgTimer = setTimeout(() => { $("msg").hidden = true; }, ms);
}
function msg(text, isErr) {
  const m = $("msg");
  clearTimeout(msgTimer);
  $("msgtext").textContent = text || "";
  m.className = "m-msg" + (isErr ? " err" : "");
  m.hidden = !text;
  if (text) msgTimer = setTimeout(() => { m.hidden = true; }, isErr ? 8000 : 5000);
}

/* ---------- status ---------- */

function setState(cls, title, glyph) {
  $("head").className = "m-head " + cls;
  $("badgetext").textContent = title;
  setGlyph("badgeglyph", glyph);
}

// quitOnly: no service answers, so there is none to shut down, and the power
// menu's first item only closes AutoDPI (the Windows app; as on macOS).
let quitOnly = false;
function nameShutdown() {
  const b = pop.querySelector('[data-act="shutdown"]');
  const hasIcon = tray.includes("quit"); // a plain `autodpi ui` has no icon to close
  b.textContent = !hasIcon ? T("Servisi kapat", "Shut down the service")
    : quitOnly ? T("AutoDPI'dan çık", "Quit AutoDPI") : T("Servisi kapat ve çık", "Shut down the service and quit");
  // Nothing to shut down before the install; a trial's service can be.
  b.hidden = quitOnly && !(hasIcon || (setup && setup.installed));
  b.disabled = !!working; // not in the middle of an install, as on macOS
  // Its name is all a screen reader says of it: what is in the menu now.
  $("power").title = !hasIcon ? T("Servisi kapat", "Shut the service down")
    : T("Güç menüsü: ", "Power menu: ") + [...pop.querySelectorAll("button:not([hidden])")].map((x) => x.textContent.replace("…", "")).join(", ");
}

async function loadStatus() {
  let s;
  try {
    s = await api("GET", "/api/status");
  } catch (e) {
    // A trial that was about to end has ended; a service that is only busy
    // for a moment in the middle of one comes back on the next look.
    if (trialEnd) { trialOver = trialEnd - Date.now() < 20000; trialEnd = 0; renderTrial(); }
    setState(...STATES.unreachable);
    $("detail").hidden = true;
    $("toggle").hidden = true;
    // Starting or installing helps only when the service is really off: not
    // when this user may not reach it, it is busy, or this window is stale.
    const [title, lead, startable] = unreachText(e);
    $("down").hidden = startable && needsRepair();
    $("downtitle").textContent = title;
    $("downlead").textContent = lead;
    $("downerr").textContent = e.kind === "gone" ? "" : e.message;
    // The Windows window sets AutoDPI up itself: a service that is not
    // installed gets an Install button, not a line to type somewhere.
    await loadSetup();
    quitOnly = e.kind !== "busy";
    nameShutdown();
    // While a setup action runs the view stays: the service is half there
    // for a moment during an install, and "Start the service" must not show.
    // Only an install or a trial: during a removal or the emergency brake
    // of an installed AutoDPI this would say "not installed yet".
    const fresh = startable && canSetup("install") && (!setup.installed || workingAct === "install" || workingAct === "trial" || workingAct === "trial-install");
    const starting = trialStarting > 0 && Date.now() - trialStarting < 25000;
    if (trialStarting && !starting) {
      trialStarting = 0;
      msg(T("Deneme başlamadı. Ayrıntı, indirdiğiniz klasördeki deneme.log dosyasında.", "The trial did not start. The details are in deneme.log in the folder you downloaded."), true);
      clearTimeout(msgTimer);
    }
    $("down").classList.toggle("fresh", fresh);
    if (fresh) {
      let title = T("AutoDPI henüz kurulmadı", "AutoDPI is not installed yet");
      let text = T("Kur'a basın; yönetici izni bir kez sorulur. Servis her açılışta kendiliğinden başlar.", "Press Install; administrator permission is asked once. The service then starts by itself at every boot.");
      if (braked) {
        title = T("Acil fren uygulandı", "The emergency brake was applied");
        text = T("AutoDPI durduruldu ve ağ ayarlarınız (DNS) eski hâline getirildi.", "AutoDPI was stopped and your network settings (DNS) were put back.");
      } else if (trialOver) {
        title = T("Deneme bitti", "The trial is over");
        text = T("AutoDPI kapandı ve ağ ayarlarınız eski hâline döndü. Sürekli kullanmak için Kur'a basın; yönetici izni bir kez sorulur.", "AutoDPI has stopped and your network settings are back to what they were. To keep it, press Install; administrator permission is asked once.");
      }
      if (starting) text = T("Deneme başlatılıyor…", "Starting the trial…");
      $("downtitle").textContent = working ? T("AutoDPI henüz kurulmadı", "AutoDPI is not installed yet") : title;
      $("downerr").textContent = working || text;
      $("downlead").textContent = "";
      $("badgetext").textContent = T("Kurulu değil", "Not installed"); // nothing to reach yet
    }
    // Settings lead to a page with nothing to show before an install: not
    // as large and blue as Install.
    $("settings").classList.toggle("primary", !fresh);
    $("setupbtns").hidden = !fresh;
    $("setupinstall").disabled = $("setuptrial").disabled = !!working || starting;
    $("setuptrial").hidden = !(fresh && canSetup("trial") && setup.folder);
    $("startsvc").hidden = fresh || !(startable && canStart);
    $("installhint").hidden = fresh || !(startable && !canStart);
    // Installed, and simply off: not "unreachable".
    if (!fresh && startable && setup && setup.installed) $("badgetext").textContent = T("Kapalı", "Off");
    // Opened from inside the zip: nothing here can work until it is unpacked.
    if (setup && setup.zip) {
      $("downtitle").textContent = T("Önce zip'i çıkarın", "Unpack the zip first");
      $("downerr").textContent = T("AutoDPI zip dosyasının içinden açıldı ve yanındaki dosyaları göremiyor. Bu pencereyi kapatın, indirdiğiniz zip'e sağ tıklayıp Tümünü ayıkla'yı seçin, sonra çıkan klasördeki AutoDPI Setup'ı açın.",
        "AutoDPI was opened from inside the zip file and cannot see the files that come with it. Close this window, right-click the zip you downloaded, choose Extract All, then open AutoDPI Setup in the folder that comes out.");
      $("downlead").textContent = "";
      $("badgetext").textContent = T("Kurulu değil", "Not installed");
      $("setupbtns").hidden = $("startsvc").hidden = $("installhint").hidden = true;
      $("settings").classList.remove("primary");
    }
    if (braked && !fresh && !working) {
      $("downtitle").textContent = T("Acil fren uygulandı", "The emergency brake was applied");
      $("downerr").textContent = T("AutoDPI durduruldu ve ağ ayarlarınız (DNS) eski hâline getirildi.", "AutoDPI was stopped and your network settings (DNS) were put back.")
        + ($("startsvc").hidden ? "" : T(" Yeniden açmak için Servisi başlat'a basın.", " Press Start the service to switch it back on."));
    }
    $("down").hidden = startable && needsRepair(); // now that setup is known
    if (qrFrom) showQR(null, false); // or Esc would close a code nobody sees
    $("body").hidden = true;
    $("coffee").hidden = true; // its pane is in there
    $("updated").textContent = "";
    renderUpdate(null);
    renderExtras("");
    return false;
  }
  $("down").hidden = true;
  $("body").hidden = false;
  $("coffee").hidden = false;
  $("settings").classList.add("primary");
  trialStarting = 0;
  if (braked || (setup && setup.done === "brake")) {
    // Running again: the brake is history, and so is its line.
    braked = false;
    if (setup && setup.done === "brake") { setup.done = ""; msg(""); if (tray.includes("dismiss")) trayAct("dismiss"); }
  }
  setState(...(STATES[s.state] || ["st-error", s.state, "st-error"]));
  trialEnd = s.trial_left > 0 ? Date.now() + s.trial_left * 1000 : 0;
  if (trialEnd) trialOver = false;
  renderTrial();
  const d = $("detail");
  d.textContent = s.detail || "";
  d.title = s.detail || "";
  d.hidden = !s.detail;

  paused = s.state === "paused";
  st = s.state;
  const t = $("toggle");
  t.hidden = false;
  t.className = "m-pill" + (paused ? " resume" : "");
  $("toggletext").textContent = paused ? T("Sürdür", "Resume") : T("Duraklat", "Pause");
  setGlyph("toggleglyph", paused ? "i-play" : "i-pause");
  t.title = paused ? T("Sürdür", "Resume") : T("Duraklat: tüm trafik serbest bırakılır (servis açık kalır)", "Pause: all traffic is let go (the service stays on)");
  t.disabled = busy;

  const n = s.network || {}, o = s.observer || {};
  const online = !!n.Online;
  $("netcard").classList.toggle("online", online);
  setGlyph("netglyph", online ? "i-wifi" : "i-wifi-slash");
  $("netlabel").textContent = n.Label || (online ? T("Henüz belirlenmedi", "Not identified yet") : T("Bağlantı yok", "No connection"));
  $("netlabel").title = n.Label || "";
  const parts = [];
  if (n.Iface) parts.push(n.Iface);
  if (n.Gateway) parts.push(T("ağ geçidi ", "gateway ") + n.Gateway);
  if (n.Provisional) parts.push(T("AS aranıyor", "looking up the AS"));
  $("netmeta").textContent = parts.join(" · ");
  $("netmeta").hidden = !parts.length;

  $("t-list").textContent = num(s.entries);
  $("t-direct").textContent = num(o.Direct);
  $("t-fallback").textContent = num(o.Fallback);
  $("engines").textContent = T("Motorlar: ", "Engines: ") + (s.engines || []).join(" › ");
  $("t-open").textContent = T(num(s.open) + " açık alan adı", num(s.open) + " open names");
  $("updated").textContent = T("autodpi " + s.version + " · pid " + s.pid + " · çalışma süresi " + s.uptime, "autodpi " + s.version + " · pid " + s.pid + " · up " + s.uptime);
  $("updated").title = T("Son güncelleme ", "Last update ") + clock.format(new Date());
  renderUpdate(s.update);
  conflictAtOpen = ""; // the service answers: it says itself whether one runs
  quitOnly = false;
  nameShutdown(); // a trial's service can be shut down early too
  renderExtras(s.conflict || "");
  return true;
}

/* ---------- folder update, conflicts ---------- */

// conflictAtOpen is what the window found when it opened. The service looks
// for itself while it runs (status.conflict); before the install, or with
// the service off, this is all there is.
let conflictAtOpen = "";
let conflictBusy = false;
let conflictStopped = 0; // when a stop went through: the service notices on its next pass
// A proxy setting left behind by another tool (Psiphon, Ultrasurf, ByeDPI's
// proxy mode): with nothing answering there no site opens, and AutoDPI gets
// the blame.
function renderProxy(p) {
  $("proxycard").hidden = !p;
  if (!p) return;
  const at = p.host + ":" + p.port;
  $("proxytitle").textContent = p.alive ? T("Sistem proxy'si açık", "The system proxy is on") : T("Eski proxy ayarı kalmış", "A proxy setting was left behind");
  $("proxytext").textContent = p.alive
    ? T("Tarayıcılar " + at + " adresindeki bir programdan geçiyor. AutoDPI ile birlikte gerekmez; ikisi aynı işi yapar.", "Browsers go through a program at " + at + ". With AutoDPI it is not needed: both do the same job.")
    : T("Ayarlar, " + at + " adresinde artık çalışmayan bir programı gösteriyor. Bu yüzden siteler AutoDPI olsa da olmasa da açılmaz.", "The settings point at " + at + ", where no program runs any more. Because of that no site opens, with AutoDPI or without it.");
}
$("proxyclear").onclick = async () => {
  $("proxyclear").disabled = true;
  try {
    const r = await api("POST", "/api/proxy/clear");
    renderProxy(r.proxy);
    msg(r.proxy ? T("Proxy ayarı hâlâ açık.", "The proxy setting is still on.") : T("Proxy ayarı kapatıldı.", "The proxy setting was turned off."), !!r.proxy);
  } catch (e) { msg(e.message, true); }
  $("proxyclear").disabled = false;
};

// needsRepair: the installed program's file is gone. The repair card says what
// to do; the one about the stopped service would offer a start that can only
// fail.
const needsRepair = () => !!(setup && setup.installed && setup.repair && canSetup("update") && !braked);

function renderExtras(live) {
  const up = !!(setup && setup.update && canSetup("update"));
  $("foldupd").hidden = !up;
  if (up) {
    $("foldupdtext").textContent = setup.repair
      ? T("Kurulu AutoDPI'ın program dosyası yerinde değil; antivirüsünüz karantinaya almış olabilir. Antivirüste AutoDPI klasörüne izin verin, sonra Güncelle'ye basın. Listeleriniz ve ayarlarınız kalır.", "The installed AutoDPI's program file is missing; your antivirus may have put it in quarantine. Allow the AutoDPI folder in your antivirus, then press Update. Your lists and settings stay.")
      : setup.same
      ? T("Bu klasördeki AutoDPI " + setup.version + ", kurulu olandan farklı bir derleme. Güncelle'ye basın; yönetici izni bir kez sorulur. Listeleriniz ve ayarlarınız kalır.", "The AutoDPI in this folder (" + setup.version + ") is a different build from the one installed. Press Update; administrator permission is asked once. Your lists and settings stay.")
      : T("Kurulu sürüm " + setup.update + ", bu klasördeki " + setup.version + ". Güncelle'ye basın; yönetici izni bir kez sorulur. Listeleriniz ve ayarlarınız kalır.", "Installed: " + setup.update + ", in this folder: " + setup.version + ". Press Update; administrator permission is asked once. Your lists and settings stay.");
    $("foldupdtitle").textContent = setup.repair ? T("AutoDPI'ın onarılması gerekiyor", "AutoDPI needs a repair") : setup.same ? T("Bu klasörde başka bir AutoDPI derlemesi var", "This folder has another build of AutoDPI") : T("Bu klasörde daha yeni bir AutoDPI var", "This folder has a newer AutoDPI");
    $("foldupdbtn").disabled = !!working || conflictBusy;
  }
  const name = Date.now() - conflictStopped < 8000 ? "" : live || conflictAtOpen;
  $("conflictcard").hidden = !name;
  if (!name) return;
  $("conflicttitle").textContent = T(name + " çalışıyor", name + " is running");
  $("conflicttext").textContent = T("AutoDPI onunla birlikte çalışamaz; ikisi aynı paketleri değiştirir. " + name + " kapanınca AutoDPI kendiliğinden devreye girer.",
    "AutoDPI cannot work next to it: both change the same packets. Once " + name + " is closed AutoDPI takes over by itself.");
  $("conflictstop").textContent = T("Durdur", "Stop it");
  $("conflictstop").disabled = conflictBusy || !!working;
}

$("foldupdbtn").onclick = () => setupAct("update");

$("conflictstop").onclick = async () => {
  if (conflictBusy || working) return; // one permission prompt at a time
  if (!(await yes(T("GoodbyeDPI ve zapret durdurulsun mu? Windows hizmeti olarak kuruluysa açılışta da başlamaz. Yönetici izni sorulur.",
    "Stop GoodbyeDPI and zapret? If they are set up as a Windows service they will not start at boot either. Administrator permission is asked."), T("Durdur", "Stop"), true))) return;
  conflictBusy = true;
  msg(T("Durduruluyor… (yönetici izni penceresini onaylayın)", "Stopping… (approve the permission prompt)"));
  clearTimeout(msgTimer);
  refresh();
  try {
    conflictAtOpen = (await api("POST", "/api/conflict/stop")).name || "";
    if (!conflictAtOpen) conflictStopped = Date.now();
    msg(conflictAtOpen ? T(conflictAtOpen + " hâlâ çalışıyor; penceresini elle kapatın.", conflictAtOpen + " is still running; close its window by hand.") : T("Durduruldu. AutoDPI birkaç saniye içinde devreye girer.", "Stopped. AutoDPI takes over within a few seconds."), !!conflictAtOpen);
  } catch (e) { msg(e.message, true); clearTimeout(msgTimer); }
  conflictBusy = false;
  refresh();
};

/* ---------- updates ---------- */

let update = null;
function renderUpdate(u) {
  update = u || null;
  $("updcheck").hidden = !u;
  const n = updateNotice(u);
  $("updbanner").hidden = !n;
  if (!n) return;
  $("updtitle").textContent = n.title;
  $("updtext").textContent = n.text;
  $("updtext").title = n.text; // four lines at most are shown
  $("updacts").replaceChildren(...n.acts.map((a, i) => {
    const b = el("button", (a === "install" && n.installLabel) || UPDATE_LABELS[a], i ? "" : "primary");
    b.type = "button";
    b.onclick = () => updateAct(a);
    return b;
  }));
}

async function updateAct(a) {
  if (a === "notes") {
    if (tray.includes("notes")) trayAct("notes");
    else if (update && update.url) window.open(update.url, "_blank", "noopener");
    return;
  }
  try {
    renderUpdate(await api("POST", "/api/update/" + a));
    if (a === "install") msg(T("Güncelleme başlatıldı.", "The update was started."));
  } catch (e) { msg(e.message, true); }
}

// The answer goes right above the button that asked.
let updResultTimer;
function updResult(text, isErr, keep) {
  const r = $("updresult");
  clearTimeout(updResultTimer);
  r.textContent = text;
  r.className = "m-updres" + (isErr ? " err" : "");
  r.hidden = !text;
  if (text && !keep) updResultTimer = setTimeout(() => { r.hidden = true; }, isErr ? 12000 : 8000);
}

$("updcheck").onclick = async () => {
  const b = $("updcheck");
  b.disabled = true;
  updResult(T("Denetleniyor…", "Checking…"), false, true);
  try {
    const u = await api("POST", "/api/update/check");
    renderUpdate(u);
    if (u.error) updResult(T("Denetlenemedi: ", "The check failed: ") + u.error, true);
    else if (u.latest) updResult(T("Sürüm " + u.latest + " hazır.", "Version " + u.latest + " is out."));
    else updResult(T("AutoDPI güncel.", "AutoDPI is up to date."));
  } catch (e) { updResult(e.message, true); }
  b.disabled = false;
};

/* ---------- recent events ---------- */

async function loadLog() {
  try { logEntries = ((await api("GET", "/api/log")) || []).slice().reverse(); }
  catch (e) { logEntries = []; }
  renderLog();
}

function renderLog() {
  const ul = $("log");
  ul.replaceChildren();
  ul.hidden = !logEntries.length;
  $("logempty").hidden = logEntries.length > 0;
  for (const x of logEntries) {
    const [sym, color, label] = kindOf(x.kind);
    const li = el("li", null, "k-" + String(x.kind).replace(/[^a-z]/g, ""));
    const ic = el("span", null, "ic kc-" + color);
    ic.append(icon(sym));
    const txt = el("div", null, "txt");
    txt.append(el("div", subjectOf(x) || label, "t1"));
    const t2 = el("div", null, "t2");
    t2.append(el("span", label, "kl kc-" + color));
    if (x.detail) t2.append(x.detail);
    txt.append(t2);
    const tm = parseTime(x.time);
    li.append(ic, txt, el("span", tm ? clock.format(tm) : "", "time"));
    li.title = label + (x.subject ? " · " + subjectOf(x) : "") + (x.detail ? "\n" + x.detail : "");
    ul.append(li);
  }
}

/* ---------- learned list ---------- */

async function loadList() {
  try {
    const r = await api("GET", "/api/list");
    const net = ((r && r.networks) || []).find((x) => x.current);
    listEntries = net ? net.entries || [] : null;
  } catch (e) { listEntries = null; }
  renderList();
}

function renderList() {
  const ul = $("list");
  ul.replaceChildren();
  const all = listEntries || [];
  const q = query.trim().toLowerCase();
  const rows = (q ? all.filter((e) => e.domain.toLowerCase().includes(q)) : all.slice())
    .sort((a, b) => ((parseTime(b.added) || 0) - (parseTime(a.added) || 0)));
  $("listcount").textContent = num(rows.length);
  $("lclear").hidden = !query;
  const empty = $("listempty");
  ul.hidden = !rows.length;
  empty.hidden = rows.length > 0;
  if (!all.length) {
    setGlyph("listemptyglyph", "i-list");
    $("listemptytext").textContent = T("Bu ağ için öğrenilmiş alan adı yok", "No domain learned for this network");
    return;
  }
  if (!rows.length) {
    setGlyph("listemptyglyph", "i-search");
    $("listemptytext").textContent = T("Eşleşme yok", "No match");
    return;
  }
  for (const e of rows) {
    const manual = e.source === "manual";
    const li = el("li", null, "e");
    const ic = el("span", null, "ic " + (manual ? "kc-gray" : "kc-green"));
    ic.append(icon(manual ? "i-person" : "i-seal"));
    const txt = el("div", null, "txt");
    txt.append(el("div", e.domain, "t1"));
    const added = parseTime(e.added);
    txt.append(el("div", sourceLabel(e.source) + (added ? " · " + ago(added) : ""), "t2"));
    li.append(ic, txt, el("span", e.engine || T("ilk motor", "first engine"), "cap"));
    let help = e.domain;
    if (e.host && e.host !== e.domain) help += T("\nSınanan: ", "\nProbe: ") + e.host;
    const c = parseTime(e.checked);
    if (c) help += T("\nSon kontrol: ", "\nLast check: ") + dateTime.format(c);
    li.title = help;
    ul.append(li);
  }
}

// The coffee button (footer) shows its pane where the two tabs' are, with
// neither tab picked; a tab, or the button again, goes back.
let lastTab = "log";
function showTab(t) {
  if (t !== "coffee") lastTab = t;
  $("coffee").setAttribute("aria-pressed", String(t === "coffee"));
  if (t !== "coffee") showQR(null, false);
  for (const b of document.querySelectorAll(".m-seg [data-tab]")) {
    const on = b.dataset.tab === t;
    b.classList.toggle("on", on);
    b.setAttribute("aria-selected", String(on));
  }
  $("pane-log").hidden = t !== "log";
  $("pane-list").hidden = t !== "list";
  $("pane-coffee").hidden = t !== "coffee";
}
for (const b of document.querySelectorAll(".m-seg [data-tab]")) b.onclick = () => showTab(b.dataset.tab);
$("lsearch").oninput = (ev) => { query = ev.target.value; renderList(); };
$("lclear").onclick = () => { query = ""; $("lsearch").value = ""; renderList(); $("lsearch").focus(); };

/* ---------- actions ---------- */

async function refresh() {
  if (await loadStatus()) await Promise.all([loadList(), loadLog()]);
}

async function trayAct(a) {
  try { await api("POST", "/api/tray/" + a); } catch (e) { msg(e.message, true); }
}

/* ---------- setup ---------- */

function canSetup(a) {
  // Removing works even when the installed program itself is gone.
  const able = setup && (setup.setup || (setup.remove && a.startsWith("uninstall")));
  return !!(able && tray.includes(a));
}

// loadSetup asks the hosting app what it can set up; it changes with an
// install or a removal, so it is asked again whenever it matters.
async function loadSetup() {
  try {
    const r = await api("GET", "/api/tray");
    tray = r.actions || [];
    setup = r.setup === undefined ? null : r;
  } catch (e) { /* the last answer stands */ }
  // A setup action that failed while this window was hidden (it closes
  // itself after half a minute out of sight): the tray app kept what was
  // said, and it is shown until it is clicked away.
  if (setup && setup.error && !working && $("msg").hidden) { msg(setup.error, true); clearTimeout(msgTimer); }
  // The same for the emergency brake or the support report done while the
  // window was out of sight: its line would have gone with the window.
  else if (setup && SETUP[setup.done] && !working && $("msg").hidden && !(setup.done === "report" && reportShown)) {
    const d = SETUP[setup.done].done;
    msg(typeof d === "function" ? d() : d);
    if (setup.done === "report") { holdMsg(60000); reportShown = true; } // once: the poll would show it again
    else clearTimeout(msgTimer);
  }
  if (setup && setup.done === "brake") braked = true;
  for (const b of pop.querySelectorAll("[data-setup]")) {
    b.hidden = !canSetup(b.dataset.act) || (b.hasAttribute("data-installed") && !setup.installed);
  }
  // Before the install there is no icon to hide.
  if (setup) pop.querySelector('[data-act="hide"]').hidden = !tray.includes("hide") || !setup.installed;
  nameShutdown();
}

const SETUP = {
  install: { busy: T("Kuruluyor… (yönetici izni penceresini onaylayın; bir dakika sürebilir)", "Installing… (approve the permission prompt; this can take a minute)"), done: T("Kuruldu.", "Installed.") },
  trial: { busy: T("Deneme başlatılıyor… (yönetici izni penceresini onaylayın)", "Starting the trial… (approve the permission prompt)"), done: T("Deneme başladı: beş dakika sonra kendiliğinden kapanır.", "The trial is running: it stops by itself in five minutes.") },
  "trial-stop": { busy: T("Deneme durduruluyor…", "Stopping the trial…"), done: T("Deneme durduruldu; ağ ayarlarınız eski hâline döndü.", "The trial was stopped; your network settings are back to what they were.") },
  "trial-install": { busy: T("Deneme durduruluyor, ardından kuruluyor… (yönetici izni penceresini onaylayın)", "Stopping the trial, then installing… (approve the permission prompt)"), done: T("Kuruldu.", "Installed.") },
  uninstall: { busy: T("Kaldırılıyor…", "Removing…"), done: T("AutoDPI kaldırıldı.", "AutoDPI was removed.") },
  "uninstall-purge": { busy: T("Kaldırılıyor…", "Removing…"), done: T("AutoDPI ve bütün verileri kaldırıldı.", "AutoDPI and all its data were removed.") },
  brake: { busy: T("Ağ eski hâline getiriliyor…", "Putting the network back…"), done: T("Ağ ayarları eski hâline getirildi; servis durduruldu.", "The network settings were put back; the service was stopped.") },
  update: { busy: T("Güncelleniyor… (yönetici izni penceresini onaylayın; bir dakika sürebilir)", "Updating… (approve the permission prompt; this can take a minute)"), done: T("Güncellendi.", "Updated.") },
  report: { busy: T("Rapor hazırlanıyor… (bir dakika sürebilir)", "Collecting the report… (this can take a minute)"),
    done: () => T("Rapor masaüstünüze yazıldı: ", "The report was written to your desktop: ") + ((setup && setup.report) || "") + T(". Açtığınız sitelerin adlarını içerir; paylaşmadan önce içine bakın ve herkese açık bir yere koymayın.", ". It names the sites you opened; look inside before sharing and do not put it anywhere public.") },
};

async function setupAct(a) {
  const s = SETUP[a];
  if (!s) return;
  if (working || conflictBusy) {
    msg(T("Önce süren işlem bitsin: ", "Wait for the one under way: ") + (working || T("durdurma", "stopping")), true);
    return;
  }
  working = s.busy;
  workingAct = a;
  nameShutdown();
  if (a === "install" || a === "trial" || a === "trial-install") trialOver = braked = false;
  if (a === "trial-stop" || a === "trial-install") { trialEnd = 0; renderTrial(); } // ended on purpose: no "the trial is over" note
  msg(s.busy);
  clearTimeout(msgTimer); // it stays until the answer comes
  refresh();
  let err = "";
  try { await api("POST", "/api/tray/" + a); } catch (e) { err = e.message; }
  working = "";
  workingAct = "";
  if (err) { msg(err, true); clearTimeout(msgTimer); } // it stays until it is clicked: the window may have been hidden meanwhile
  else {
    if (a === "brake") braked = true;
    if (a === "trial") trialStarting = Date.now();
    msg(typeof s.done === "function" ? s.done() : s.done);
    if (a === "report") holdMsg(60000); // a path and a warning: not gone in five seconds, nor there for good
  }
  await loadSetup();
  refresh();
}
$("setupinstall").onclick = () => setupAct("install");
$("msg").addEventListener("click", () => { msg(""); if (tray.includes("dismiss")) trayAct("dismiss"); });
$("setuptrial").onclick = () => setupAct("trial");
$("trialinstall").onclick = () => setupAct("trial-install");
$("trialstop").onclick = () => setupAct("trial-stop");

$("toggle").onclick = async () => {
  busy = true;
  $("toggle").disabled = true;
  const resuming = paused;
  try { await api("POST", resuming ? "/api/resume" : "/api/pause"); } catch (e) { msg(e.message, true); busy = false; refresh(); return; }
  // The service applies it in the background: follow the state until it
  // settles, as the macOS popover does.
  for (let i = 0; i < 16; i++) {
    if (!(await loadStatus()) || (resuming ? !paused && st !== "starting" : paused)) break;
    await new Promise((r) => setTimeout(r, 500));
  }
  busy = false;
  refresh();
};
$("coffee").onclick = () => showTab($("coffee").getAttribute("aria-pressed") === "true" ? lastTab : "coffee");
let qrFrom = null; // the row whose code is shown
// showQR shows a row's QR code big in the pane (null: the rows again, with
// the focus back on the row's button unless the pane itself is going).
function showQR(li, refocus = true) {
  const was = $("pane-coffee").classList.toggle("qr", !!li) ? null : qrFrom;
  $("qrview").hidden = !li;
  $("body").classList.remove("qrroom");
  qrFrom = li;
  if (was && refocus) was.querySelector("[data-qr]").focus();
  if (!li) return;
  $("qrimg").replaceChildren(li.querySelector("template").content.cloneNode(true));
  $("qrname").textContent = li.dataset.name;
  $("qraddr").textContent = li.dataset.addr;
  fitQR();
  $("qrback").focus();
}
// fitQR makes room when the code does not fit, also when a card comes up
// above it later. Only ever on: off again would not fit again.
function fitQR() {
  if (qrFrom && $("pane-coffee").clientHeight < $("qrview").offsetHeight) $("body").classList.add("qrroom");
}
new ResizeObserver(fitQR).observe($("pane-coffee"));
for (const b of document.querySelectorAll("#pane-coffee [data-qr]")) b.onclick = () => showQR(b.closest("li"));
$("qrback").onclick = () => showQR(null);
$("sponsor").onclick = () => {
  if (tray.includes("sponsor")) trayAct("sponsor");
  else window.open($("sponsor").dataset.url, "_blank", "noopener");
};
setupCoins();
$("settings").onclick = () => {
  if (tray.includes("panel")) trayAct("panel");
  else window.open("/?t=" + encodeURIComponent(TOKEN), "_blank", "noopener");
};
$("startsvc").onclick = async () => {
  $("startsvc").disabled = true;
  await trayAct("start-service");
  setTimeout(() => { $("startsvc").disabled = false; refresh(); }, 3000);
};

/* ---------- questions ---------- */

// ask puts a question inside the window and resolves to the value of the
// button pressed, or null for Cancel and Esc. confirm() opened the browser's
// own box: wider than this window, it ran off the screen with its Cancel
// button and was headed "127.0.0.1:<port> says", and the tray window, which
// hides when it loses the focus, sometimes took it along unanswered.
// While a question is open the rest of the window is inert (no Tab out of
// it, no second menu), and a question that can do harm has the focus on
// Cancel, so a held Enter does not answer it.
let askDone = null;
// check: the label of a box under the text (unticked); its state is read
// from $("askcheckbox") once the answer is in.
function ask(text, choices, check) {
  if (askDone) askDone(null);
  $("askcheck").hidden = !check;
  $("askchecktext").textContent = check || "";
  $("askcheckbox").checked = false;
  // Focus goes back where it was; from a menu item (hidden by then), to the
  // power button that opened the menu.
  const back = $("powermenu").contains(document.activeElement) ? $("power") : document.activeElement;
  $("asktext").textContent = text;
  const btns = choices.concat([{ label: T("Vazgeç", "Cancel"), value: null }]);
  $("askbtns").replaceChildren(...btns.map((c) => {
    const b = el("button", c.label, "m-btn" + (c.primary ? " primary" : "") + (c.danger ? " danger" : ""));
    b.type = "button";
    b.onclick = () => askDone(c.value);
    return b;
  }));
  const behind = [...document.body.children].filter((x) => x.id !== "ask" && x.tagName !== "SCRIPT");
  for (const x of behind) x.inert = true;
  $("ask").hidden = false;
  const all = $("askbtns").querySelectorAll("button");
  // With the ring showing: focused without it, the first Tab moved it on to
  // the button that does the thing, and that looked like where it started.
  (choices.some((c) => c.danger) ? all[all.length - 1] : all[0]).focus({ focusVisible: true });
  return new Promise((resolve) => {
    askDone = (v) => {
      askDone = null;
      $("ask").hidden = true;
      for (const x of behind) x.inert = false;
      if (back && back.focus) back.focus();
      resolve(v);
    };
  });
}
const yes = (text, label, danger) => ask(text, [{ label, value: true, primary: !danger, danger }]).then((v) => v === true);

const pop = $("powermenu");
function menu(open) {
  if (open && !pop.querySelector("button:not([hidden])")) return; // nothing to offer
  pop.hidden = !open;
  $("power").setAttribute("aria-expanded", String(open));
  if (open) pop.querySelector("button:not([hidden]):not(:disabled)")?.focus();
}
$("power").onclick = (e) => { e.stopPropagation(); menu(pop.hidden); };
document.addEventListener("click", () => menu(false));
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") {
    if (askDone) askDone(null);
    else if (!pop.hidden) menu(false);
    else if (qrFrom) showQR(null);
    else if (tray.includes("close")) trayAct("close");
  }
});
pop.onclick = async (e) => {
  const b = e.target.closest("button");
  if (!b) return;
  menu(false);
  const a = b.dataset.act;
  if (a === "report") { setupAct("report"); return; }
  if (a === "brake") {
    if (await yes(T("AutoDPI durdurulur ve ağ ayarlarınız (DNS) eski hâline getirilir. İnternetiniz AutoDPI yüzünden çalışmıyorsa bunu kullanın.",
      "AutoDPI is stopped and your network settings (DNS) are put back. Use this when your internet does not work because of AutoDPI."),
      T("Acil freni uygula", "Apply the emergency brake"), true)) setupAct("brake");
    return;
  }
  if (a === "uninstall") {
    const how = await ask(T("AutoDPI kaldırılsın mı? Servis durdurulur ve kaldırılır, ağ ayarlarınız eski hâline döner.\n\nÖğrenilen listeler, günlükler ve ayarlar sonraki bir kurulum için saklanabilir ya da silinebilir.",
      "Remove AutoDPI? The service is stopped and removed, and your network settings go back to what they were.\n\nThe learned lists, the logs and the settings can be kept for a later install, or deleted."), [
      { label: T("Kaldır, listeler kalsın", "Remove, keep the lists"), value: "uninstall", primary: true },
      { label: T("Kaldır ve her şeyi sil", "Remove and delete everything"), value: "uninstall-purge", danger: true },
    ]);
    if (how) setupAct(how);
    return;
  }
  if (a === "shutdown" && quitOnly && tray.includes("quit")) { trayAct("quit"); return; }
  if (a === "shutdown") {
    if (!(await yes(T("Servis kapatılsın mı? Yeniden başlatılana kadar engelli siteler açılmaz.",
      "Shut the service down? Blocked sites do not open until it is started again."), T("Servisi kapat", "Shut it down"), true))) return;
    try { await api("POST", "/api/maint/shutdown"); }
    catch (err) { msg(T("Servis kapatılamadı: ", "The service did not shut down: ") + err.message, true); return; }
    if (tray.includes("quit")) trayAct("quit");
    else { msg(T("Servis kapatıldı.", "The service was shut down.")); refresh(); }
    return;
  }
  if (a === "hide") {
    // As on macOS: one question, and the box is what "close the icon only"
    // used to be (gone now, back at the next sign-in).
    const v = await ask(T("Simge gizlenecek. AutoDPI arka planda çalışmaya devam eder.\n\nSimgeyi geri getirmek için Başlat menüsünden AutoDPI'ı açın.",
      "The icon goes away. AutoDPI keeps running in the background.\n\nOpen AutoDPI from the Start menu to bring the icon back."),
      [{ label: T("Simgeyi gizle", "Hide the icon"), value: "hide", primary: true }],
      T("Bir sonraki oturum açılışında geri gelsin", "Bring it back at the next sign-in"));
    if (v) trayAct($("askcheckbox").checked ? "quit" : "hide");
    return;
  }
  trayAct(a);
};

(async () => {
  try { tray = (await api("GET", "/api/tray")).actions || []; } catch (e) { tray = []; }
  for (const b of pop.querySelectorAll("[data-tray]")) b.hidden = !tray.includes(b.dataset.act);
  await loadSetup();
  // Looked for once, when the window opens (see conflictAtOpen); a page
  // server that cannot look (macOS) answers 404, and there is nothing to show.
  try { conflictAtOpen = (await api("POST", "/api/conflict")).name || ""; } catch (e) { conflictAtOpen = ""; }
  // A proxy setting left pointing at this computer, looked for once too
  // (the macOS app has the same card).
  try { renderProxy((await api("POST", "/api/proxy")).proxy); } catch (e) { renderProxy(null); }
  canStart = tray.includes("start-service");
  $("startsvc").hidden = !canStart;
  $("installhint").hidden = canStart;
  // No button to install with (a plain `autodpi ui` page): say where the
  // button is, not what to type.
  $("installtext").textContent = WIN ? T("Kurmak için indirdiğiniz klasördeki \"AutoDPI Setup\" programını açın (klasörün tamamı çıkarılmış olmalı).", "To install, open \"AutoDPI Setup\" in the folder you downloaded (the whole folder must be extracted).") : T("Kurmak için AutoDPI uygulamasını açıp Kur'a basın.", "To install, open the AutoDPI app and press Install.");
  nameShutdown();
  refresh();
  setInterval(() => { if (document.visibilityState === "visible") refresh(); }, 3000);
  document.addEventListener("visibilitychange", () => { if (document.visibilityState === "visible") refresh(); });
})();
