"use strict";

const api = window.go.core.Service, win = window.go.main.App;
const $ = (q, el = document) => el.querySelector(q);
const $$ = (q, el = document) => [...el.querySelectorAll(q)];
const esc = v => String(v ?? "").replace(/[&<>"']/g, c => `&#${c.charCodeAt(0)};`);

let S = null;            // keadaan terakhir dari Go
let skew = 0;            // selisih jam Go dan jam tampilan, dalam detik
let view = { name: "today" };
let kanbanProject = 0;
let again = false;       // pengguna memilih clock-in lagi setelah sesi selesai
let recap = { kind: "week", anchor: null, data: null, error: "", seq: 0 };
let lock = null;         // jenis dialog terkunci yang sedang tampil

const LATE = 5 * 60;     // lewat dari ini, pengguna ditanya soal waktu yang lewat
const COLORS = ["#1f4d3a", "#7fa58c", "#cdbb8c", "#8a5a3c", "#5f7f95", "#b98a7a"];
const NAV = [["today", "Hari ini"], ["projects", "Project"], ["kanban", "Kanban"], ["todo", "To-do"], ["adhoc", "Adhoc"], ["recap", "Rekap waktu"]];
const STAGES = [["plan", "Rencana"], ["doing", "Dikerjakan"], ["review", "Ditinjau"], ["done", "Selesai"]];
const KIND = { card: "Kanban", todo: "To-do", adhoc: "Adhoc" };

// ---- Waktu dan teks ----

const now = () => Math.floor(Date.now() / 1000 + skew);
const dur = sec => { const m = Math.round(Math.max(0, sec) / 60), h = Math.floor(m / 60); return h ? (m % 60 ? `${h}j ${m % 60}m` : `${h}j`) : `${m}m`; };
const left = sec => dur(Math.ceil(Math.max(0, sec) / 60) * 60);
const clock = t => new Date(t * 1000).toLocaleTimeString("id-ID", { hour: "2-digit", minute: "2-digit", hour12: false }).replace(":", ".");
const ymd = d => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
const day = v => new Date(v + "T00:00:00");
const addDays = (v, n) => { const d = day(v); d.setDate(d.getDate() + n); return ymd(d); };
const fmt = (v, o) => day(v).toLocaleDateString("id-ID", o);
const dmy = v => fmt(v, { day: "numeric", month: "long" });
const dateOf = t => ymd(new Date(t * 1000));
const dueText = v => !v ? "" : v === S.today ? "Hari ini" : v === addDays(S.today, 1) ? "Besok" : fmt(v, { day: "numeric", month: "short" });
const hours = min => dur(min * 60);

// ---- Pencarian di keadaan ----

const ws = id => S.workspaces.find(w => w.id === id);
const task = id => S.tasks.find(t => t.id === id);
const project = id => S.projects.find(p => p.id === id);
const openWs = () => S.workspaces.filter(w => !w.archived);
const color = id => COLORS[Math.max(0, S.workspaces.findIndex(w => w.id === id)) % COLORS.length];
const taskName = id => task(id)?.title ?? "Tanpa tugas";
const visible = t => !ws(t.wsId)?.archived && (t.kind !== "card" || !!project(t.projectId));

// Detik yang bertambah sejak keadaan terakhir, berhenti di jam selesai.
const ticked = () => S.active ? Math.max(0, Math.min(now(), S.active.plannedEnd) - Math.min(S.now, S.active.plannedEnd)) : 0;
const worked = () => S.active ? Math.min(now(), S.active.plannedEnd) - S.active.start : 0;
const spent = t => t.sec + (S.active?.taskId === t.id ? ticked() : 0);
const inSession = id => (S.activeTime.find(x => x.taskId === id)?.sec ?? 0) + (S.active?.taskId === id ? ticked() : 0);
const expired = () => S.active && now() >= S.active.plannedEnd;
const dueNow = t => t.stage !== "done" && visible(t) && ((t.due && t.due <= S.today) || (t.kind === "card" && t.stage === "doing") || (t.kind === "adhoc"));

// ---- Muat dan jalankan aksi ----

async function load() {
  S = await api.State();
  skew = S.now - Date.now() / 1000;
}

const errText = e => { const m = String(e?.message ?? e).trim(); return m.charAt(0).toUpperCase() + m.slice(1); };

function say(text) {
  const el = $("#msg");
  el.textContent = text;
  el.hidden = false;
  clearTimeout(say.timer);
  say.timer = setTimeout(() => { el.hidden = true; }, 5000);
}

// Menjalankan aksi lalu menyegarkan tampilan. Galat muncul di dialog bila terbuka.
async function act(fn, done) {
  try {
    await fn();
    await load();
  } catch (e) {
    const box = $("#dlg[open] .err");
    if (box) box.textContent = errText(e); else say(errText(e));
    return false;
  }
  if (done) done();
  render();
  return true;
}

function openPage(name, extra) {
  view = { name, ...extra };
  if (name === "recap") { recap.anchor = S.today; loadRecap(); }
  if (name === "adhoc") loadRecap("week", S.today);
  render();
  $("#main").scrollTop = 0;
  $("#main").focus();
}

// ---- Potongan tampilan ----

const btn = (act, label, cls = "", data = "", dis = false) => `<button type="button" class="btn ${cls}" data-act="${act}" ${data} ${dis ? "disabled" : ""}>${esc(label)}</button>`;
const head = (title, right = "", sub = "") => `<div class="row wrap"><div class="grow"><h1>${esc(title)}</h1>${sub ? `<small class="muted">${esc(sub)}</small>` : ""}</div>${right}</div>`;
const empty = (title, text, action = "") => `<section class="panel empty fill"><h1>${esc(title)}</h1><p class="muted">${esc(text)}</p>${action}</section>`;
const chips = (name, legend, list, value) => `<fieldset class="chips"><legend>${esc(legend)}</legend>${list.map(([v, l]) => `<label class="chip"><input type="radio" name="${name}" value="${v}" ${String(v) === String(value) ? "checked" : ""}>${esc(l)}</label>`).join("")}</fieldset>`;
const field = (label, control) => `<label class="field"><span>${esc(label)}</span>${control}</label>`;
const options = (list, value) => list.map(([v, l]) => `<option value="${v}" ${String(v) === String(value) ? "selected" : ""}>${esc(l)}</option>`).join("");
const tick = (fn, cls = "") => `<span class="num ${cls}" data-tick="${fn}">${TICK[fn]()}</span>`;

const TICK = {
  left: () => S.active ? left(S.active.plannedEnd - now()) : "",
  worked: () => dur(worked()),
  time: () => clock(now()),
  late: () => S.active ? `Lewat ${dur(now() - S.active.plannedEnd)} dari jam selesai` : "",
  gapYes: () => S.active ? `Ya, saya bekerja sampai ${clock(now())}` : "",
  gapTotal: () => S.active ? `Tercatat ${dur(now() - S.active.start)}` : "",
  gapAsk: () => S.active ? `Waktu ${clock(S.active.plannedEnd)} sampai ${clock(now())} dihitung kerja?` : "",
};

// Garis hari: jalur jam 08 sampai 18, melebar bila ada sesi di luar itu.
function ruler(segs, { mark, labels = true } = {}) {
  const base = day(S.today).getTime() / 1000, h = t => Math.min(24, Math.max(0, (t - base) / 3600));
  const pts = segs.flatMap(s => [h(s.from), h(s.to)]).concat(mark ? [h(mark)] : []);
  const lo = Math.min(8, ...pts.map(Math.floor)), hi = Math.max(18, ...pts.map(Math.ceil));
  const x = v => ((v - lo) / (hi - lo) * 100).toFixed(2);
  const step = hi - lo > 14 ? 4 : 2, ticks = [];
  for (let v = lo; v < hi; v += step) if (hi - v >= step / 2 || v === lo) ticks.push(v);
  ticks.push(hi);
  return `<div class="ruler" role="img" aria-label="${esc(segs.map(s => `${s.label} ${clock(s.from)} sampai ${clock(s.to)}`).join(", ") || "Belum ada sesi")}">
    ${labels && mark ? `<div class="now"><span class="num" style="left:${x(h(mark))}%">${clock(mark)}</span></div>` : ""}
    <div class="track">${segs.filter(s => s.to > s.from).map(s => `<i class="${s.kind || ""}" style="left:${x(h(s.from))}%;width:${(x(h(s.to)) - x(h(s.from))).toFixed(2)}%"></i>`).join("")}${mark ? `<b style="left:${x(h(mark))}%"></b>` : ""}</div>
    ${labels ? `<div class="ticks">${ticks.map(v => `<span style="left:${x(v)}%">${String(v).padStart(2, "0")}.00</span>`).join("")}</div>` : ""}</div>`;
}

function activeSegs() {
  const a = S.active, t = Math.min(now(), a.plannedEnd);
  const before = S.todaySpans.filter(s => s.end <= a.start).map(s => ({ from: s.start, to: s.end, label: "Tercatat" }));
  return [...before, { from: t, to: a.plannedEnd, kind: "plan", label: "Rencana" }, { from: a.start, to: t, label: "Tercatat" }];
}

function taskMeta(t) {
  const p = project(t.projectId);
  return [KIND[t.kind], p?.name, t.requester && `diminta ${t.requester}`].filter(Boolean).join(", ");
}

function taskRow(t, { time = spent(t), meta = taskMeta(t), start = false, extra = "" } = {}) {
  const on = S.active?.taskId === t.id, done = t.stage === "done";
  const canStart = start && !done && S.active && S.active.wsId === t.wsId;
  return `<li class="task ${on ? "on" : ""} ${done ? "done" : ""}">
    <input type="checkbox" data-act="toggle" data-id="${t.id}" ${done ? "checked" : ""} aria-label="Tandai ${esc(t.title)} selesai">
    <div class="grow"><button type="button" class="name ${on ? "strong" : ""}" data-act="edit" data-id="${t.id}">${esc(t.title)}</button><small class="muted">${esc(meta)}${on ? ", sedang berjalan" : ""}</small></div>
    <span class="num strong ${on ? "" : "muted"}" ${on ? `data-run="${t.id}"` : ""}>${typeof time === "number" ? dur(time) : esc(time)}</span>
    ${canStart ? (on ? btn("pause", "Jeda", "alt slim") : btn("start", "Mulai", "alt slim", `data-id="${t.id}"`)) : ""}${extra}</li>`;
}

// ---- Kerangka ----

function render() {
  const current = { project: "projects", projectForm: "projects" }[view.name] || view.name;
  $("#side").innerHTML = `<ul>${NAV.map(([k, l], i) => `<li><button type="button" data-act="nav" data-view="${k}" ${k === current ? 'aria-current="page"' : ""}><span class="grow">${l}</span><small class="muted">Ctrl ${i + 1}</small></button></li>`).join("")}</ul>
    <div><p><small class="muted">Workspace hari ini</small></p><ul>${openWs().map(w => `<li><button type="button" data-act="editWs" data-id="${w.id}" title="Ubah ${esc(w.name)}"><span class="grow cut">${esc(w.name)}</span><span class="num strong" data-ws="${w.id}"></span></button></li>`).join("")}</ul>${btn("newWs", "Tambah workspace", "text")}</div>`;
  $("#strip").innerHTML = view.name === "today" ? "" : stripView();
  $("#main").innerHTML = VIEWS[view.name]();
  $("#mini").innerHTML = S.active ? `<span class="strong cut">${esc(ws(S.active.wsId).name)}</span><div class="row end">${tick("left", "left")}<span class="muted">tersisa sampai ${clock(S.active.plannedEnd)}</span></div><small class="muted cut">${esc(taskName(S.active.taskId))}</small><div class="row">${btn("full", "Buka aplikasi", "light slim")}${btn("clockOut", "Clock-out", "light slim")}</div>` : "";
  if (!S.active) { $("#warn").hidden = true; if (document.body.classList.contains("mini")) ACT.full(); }
  if ($("#clockin")) previewClockIn();
  onTick();
}

function stripView() {
  if (!S.active) return `<span class="grow muted">Belum clock-in. Waktu tidak sedang dicatat.</span>${btn("nav", "Clock-in", "", 'data-view="today"')}`;
  return `<div class="who"><div class="strong cut">${esc(ws(S.active.wsId).name)}</div><small class="muted cut" style="display:block">${esc(taskName(S.active.taskId))}</small></div>
    ${ruler(activeSegs(), { mark: Math.min(now(), S.active.plannedEnd), labels: false })}
    <div class="row grow">${tick("left", "left")}<small class="muted">sampai ${clock(S.active.plannedEnd)}</small></div>${btn("clockOut", "Clock-out", "alt")}`;
}

// Memperbarui angka saja setiap detik, supaya isian yang sedang diketik tidak hilang.
function onTick() {
  if (!S) return;
  if (ymd(new Date(now() * 1000)) !== S.today) { load().then(render); return; }
  for (const el of $$("[data-tick]")) { const v = TICK[el.dataset.tick](); if (el.textContent !== v) el.textContent = v; }
  for (const el of $$("[data-run]")) { const id = +el.dataset.run, t = task(id); if (t || !id) el.textContent = dur(view.name === "today" ? inSession(id) : spent(t)); }
  for (const el of $$("[data-ws]")) { const w = ws(+el.dataset.ws); el.textContent = dur(w.todaySec + (S.active?.wsId === w.id ? ticked() : 0)); }
  const minute = Math.floor(now() / 60);
  if (minute !== onTick.minute) {
    onTick.minute = minute;
    for (const el of $$("[data-ruler]")) el.innerHTML = ruler(activeSegs(), { mark: Math.min(now(), S.active.plannedEnd) });
    if (S.active && view.name !== "today") { const r = $("#strip .ruler"); if (r) r.outerHTML = ruler(activeSegs(), { mark: Math.min(now(), S.active.plannedEnd), labels: false }); }
    if ($("#clockin")) previewClockIn();
  }
  if (expired()) showLock();
}

// ---- Halaman ----

const VIEWS = {
  today() {
    const title = fmt(S.today, { weekday: "long", day: "numeric", month: "long" });
    if (!openWs().length) return head(title) + empty("Mulai dari satu workspace", "Workspace adalah instansi, klien, atau tim tempat Anda bekerja. Jam kerja, project, dan tugas dicatat terpisah untuk tiap workspace.", btn("newWs", "Tambah workspace pertama"));
    if (S.active) return activeView(title);
    if (S.last && !again) return doneView(title);
    return idleView(title);
  },

  projects() {
    const list = S.projects;
    return head("Project", btn("newProject", "Buat project", "", "", !openWs().length)) + (list.length
      ? `<div class="stack">${list.map(p => { const n = p.milestones.filter(m => m.doneAt).length; return `<button type="button" class="proj" data-act="openProject" data-id="${p.id}"><span class="stack tight grow"><h2>${esc(p.name)}</h2><small class="muted">${esc(ws(p.wsId).name)}</small></span><span class="pct num">${p.progress}%</span><span class="stack">${segBar(p)}<small class="muted">${n} dari ${p.milestones.length} milestone selesai</small></span><span class="stack tight"><span class="strong">${dur(p.sec)} tercatat</span><small class="muted">${p.due ? "Target " + dmy(p.due) : "Tanpa target tanggal"}</small></span></button>`; }).join("")}</div><small class="muted">Persentase dihitung dari bobot milestone yang sudah selesai.</small>`
      : empty("Belum ada project", openWs().length ? "Buat project, lalu pecah menjadi milestone. Persentasenya naik setiap satu milestone selesai." : "Tambah workspace dulu, lalu buat project di dalamnya.", openWs().length ? btn("newProject", "Buat project pertama") : btn("newWs", "Tambah workspace pertama")));
  },

  project() {
    const p = project(view.id);
    if (!p) return head("Project") + empty("Project tidak ditemukan", "Project ini mungkin sudah diarsipkan.", btn("nav", "Semua project", "", 'data-view="projects"'));
    const n = p.milestones.filter(m => m.doneAt).length, cur = p.milestones.findIndex(m => !m.doneAt), half = Math.ceil(p.milestones.length / 2);
    const rows = p.milestones.map((m, i) => {
      const open = S.tasks.filter(t => t.milestoneId === m.id && t.stage !== "done").length;
      const meta = m.doneAt ? `Selesai ${dmy(dateOf(m.doneAt))}` : [m.due && `Target ${dmy(m.due)}`, open && `${open} kartu belum selesai`].filter(Boolean).join(", ") || "Belum ada kartu";
      return `<li class="task ${i === cur ? "on" : ""}"><input type="checkbox" data-act="milestone" data-id="${m.id}" ${m.doneAt ? "checked" : ""} aria-label="Tandai milestone ${i + 1} selesai"><div class="grow"><span class="name ${i === cur ? "strong" : ""}">${i + 1}. ${esc(m.name)}</span><small class="muted">${esc(meta)}. Bobot ${m.weight}%</small></div><span class="num strong muted">${dur(m.sec)}</span></li>`;
    });
    return head(p.name, btn("nav", "Semua project", "text", 'data-view="projects"') + btn("editProject", "Ubah project", "alt", `data-id="${p.id}"`) + btn("openKanban", "Buka Kanban", "alt", `data-id="${p.id}"`), ws(p.wsId).name)
      + `<section class="hero"><div class="row end wrap"><span class="display">${p.progress}%</span><span class="muted grow beside">${n} dari ${p.milestones.length} milestone selesai</span><div class="right beside"><div class="strong">${p.due ? "Target " + dmy(p.due) : "Tanpa target tanggal"}</div><div class="muted">${dur(p.sec)} tercatat</div></div></div>${segBar(p, true)}</section>
      <div class="halves"><ul>${rows.slice(0, half).join("")}</ul><ul>${rows.slice(half).join("")}</ul></div>`;
  },

  projectForm() {
    const f = view.form;
    return `<form id="pform" class="stack wide" novalidate>${head(f.id ? "Ubah project" : "Buat project", btn("cancelProject", "Batal", "text") + `<button class="btn">${f.id ? "Simpan perubahan" : "Simpan project"}</button>`)}<p class="err" role="alert"></p>
      <div class="mform"><div class="stack" style="gap:16px">
        ${field("Nama project", `<input name="name" value="${esc(f.name)}" placeholder="Contoh: Project A" autocomplete="off">`)}
        ${field("Workspace", `<select name="wsId" ${f.id ? "disabled" : ""}>${options(openWs().map(w => [w.id, w.name]), f.wsId)}</select>`)}
        ${field("Target selesai (opsional)", `<input type="date" name="due" value="${f.due}">`)}
        ${chips("count", "Jumlah milestone", [3, 5, 8, 10].map(n => [n, n]), f.milestones.length)}
        <small class="muted">Mengganti jumlah akan membagi bobot rata. Besarkan bobot untuk milestone yang lebih berat.</small>
        ${f.id ? `<div>${btn("archiveProject", "Arsipkan project", "danger", `data-id="${f.id}"`)}</div>` : ""}</div>
      <div class="stack"><div class="mrow small muted"><span></span><span>Milestone</span><span>Target</span><span>Bobot (%)</span><span></span></div>
        ${f.milestones.map((m, i) => `<div class="mrow"><span class="strong muted right">${i + 1}</span><input data-m="name" data-i="${i}" value="${esc(m.name)}" placeholder="${i === f.milestones.length - 1 ? "Contoh: Selesai dan serah terima" : "Nama milestone"}" aria-label="Nama milestone ${i + 1}" autocomplete="off"><input type="date" data-m="due" data-i="${i}" value="${m.due}" aria-label="Target milestone ${i + 1}"><input type="number" min="1" max="100" data-m="weight" data-i="${i}" value="${m.weight}" aria-label="Bobot milestone ${i + 1}">${f.milestones.length > 1 ? `<button type="button" class="btn text slim" style="padding:0" data-act="dropMs" data-i="${i}" aria-label="Hapus milestone ${i + 1}" title="Hapus">×</button>` : "<span></span>"}</div>`).join("")}
        <div class="row">${btn("addMs", "Tambah milestone", "text")}${btn("evenMs", "Bagi rata bobot", "text")}<span class="grow right strong">Total bobot <span id="wsum"></span></span></div></div></div></form>`;
  },

  kanban() {
    if (!S.projects.length) return head("Kanban") + empty("Belum ada project", "Kartu Kanban selalu milik satu project. Buat project dulu.", btn("nav", "Buka Project", "", 'data-view="projects"'));
    if (!project(kanbanProject)) kanbanProject = (S.projects.find(p => p.wsId === S.active?.wsId) ?? S.projects[0]).id;
    const p = project(kanbanProject), cards = S.tasks.filter(t => t.kind === "card" && t.projectId === p.id);
    const pick = `<label class="row"><span class="small">Project</span><select id="kpick" style="min-width:220px">${options(S.projects.map(x => [x.id, `${x.name} (${ws(x.wsId).name})`]), p.id)}</select></label>`;
    const h = head("Kanban", pick + btn("newCard", "Tambah kartu"));
    if (!cards.length) return h + empty("Belum ada kartu di project ini", "Pecah pekerjaan menjadi kartu. Timer mencatat waktu ke kartu yang sedang Anda kerjakan.", btn("newCard", "Tambah kartu pertama"));
    return h + `<div class="board fill">${STAGES.map(([k, l]) => { const list = cards.filter(c => c.stage === k); return `<section class="col" data-stage="${k}" aria-label="${l}"><header><span class="strong">${l}</span><span class="muted">${list.length}</span></header>${list.map(c => {
      const late = c.due && c.due < S.today && k !== "done", m = p.milestones.findIndex(x => x.id === c.milestoneId);
      return `<button type="button" class="card ${S.active?.taskId === c.id ? "on" : ""}" draggable="true" data-act="edit" data-id="${c.id}"><span class="strong">${esc(c.title)}</span>${m >= 0 ? `<small class="muted cut">Milestone ${m + 1}: ${esc(p.milestones[m].name)}</small>` : ""}<span class="row small muted"><span class="grow ${late ? "late" : ""}">${late ? "Lewat " : ""}${esc(dueText(c.due))}</span><span class="num">${dur(spent(c))}${c.estMin ? " dari " + hours(c.estMin) : ""}</span></span></button>`;
    }).join("")}</section>`; }).join("")}</div>`;
  },

  todo() {
    if (!openWs().length) return head("To-do") + empty("Belum ada workspace", "To-do selalu milik satu workspace.", btn("newWs", "Tambah workspace pertama"));
    const all = S.tasks.filter(t => t.kind === "todo" && visible(t)), open = all.filter(t => t.stage !== "done"), tom = addDays(S.today, 1);
    const groups = [["Terlambat", t => t.due && t.due < S.today], ["Hari ini", t => t.due === S.today], ["Besok", t => t.due === tom], ["Nanti", t => t.due > tom], ["Tanpa tanggal", t => !t.due]];
    const meta = t => [ws(t.wsId).name, t.due && t.due !== S.today && t.due !== tom && dmy(t.due)].filter(Boolean).join(", ");
    const week = addDays(S.today, -6), done = all.filter(t => t.stage === "done" && dateOf(t.doneAt) >= week).sort((a, b) => b.doneAt - a.doneAt);
    return head("To-do") + `<form id="addTodo" class="row end" novalidate><div class="grow">${field("To-do baru", `<input name="title" placeholder="Tulis tugas, lalu tekan Enter" autocomplete="off">`)}</div>${field("Workspace", `<select name="wsId">${options(openWs().map(w => [w.id, w.name]), S.active?.wsId)}</select>`)}${field("Tenggat", `<input type="date" name="due" value="${S.today}">`)}<button class="btn">Tambah to-do</button></form>
      <div class="two"><div class="stack wide">${open.length ? groups.map(([g, f]) => { const l = open.filter(f); return l.length ? `<section><h2>${g}</h2><ul>${l.map(t => taskRow(t, { meta: meta(t), start: true })).join("")}</ul></section>` : ""; }).join("") : `<p class="muted">Tidak ada to-do yang menunggu. Tulis yang baru di atas.</p>`}</div>
      <section><h2>Selesai 7 hari terakhir</h2>${done.length ? `<ul>${done.map(t => taskRow(t, { meta: ws(t.wsId).name })).join("")}</ul>` : `<p class="muted">Belum ada.</p>`}</section></div>`;
  },

  adhoc() {
    const list = S.tasks.filter(t => t.kind === "adhoc" && visible(t)).sort((a, b) => b.createdAt - a.createdAt).slice(0, 50);
    const r = recap.data, sum = r ? r.rows.reduce((n, x) => n + x.adhoc, 0) : 0;
    return head("Adhoc", "", "Pekerjaan mendadak di luar project dan to-do.")
      + (S.active ? `<form id="addAdhoc" class="row end" novalidate><div class="grow">${field("Yang dikerjakan", `<input name="title" placeholder="Contoh: kirim ulang logo ke percetakan" autocomplete="off">`)}</div>${field("Diminta oleh (opsional)", `<input name="requester" placeholder="Nama orang atau tim" autocomplete="off">`)}<button class="btn">Mulai sekarang</button></form>` : `<div class="panel row"><span class="grow">Clock-in dulu untuk mencatat pekerjaan adhoc.</span>${btn("nav", "Clock-in", "", 'data-view="today"')}</div>`)
      + (r ? `<div class="row end"><h1>${dur(sum)}</h1><span class="muted">dari ${dur(r.total)} jam kerja minggu ini</span></div>` : "")
      + (list.length ? `<ul>${list.map(t => taskRow(t, { meta: [ws(t.wsId).name, dmy(dateOf(t.createdAt)), t.requester && `diminta ${t.requester}`].filter(Boolean).join(", "), start: true, extra: btn("toCard", "Jadikan kartu", "text slim", `data-id="${t.id}"`, !S.projects.some(p => p.wsId === t.wsId)) })).join("")}</ul>` : `<p class="muted">Belum ada pekerjaan adhoc yang tercatat.</p>`);
  },

  recap() {
    const r = recap.data, week = recap.kind === "week";
    const label = !r ? "" : week ? `${fmt(r.from, { day: "numeric", month: r.from.slice(0, 7) === r.to.slice(0, 7) ? undefined : "long" })} sampai ${fmt(r.to, { day: "numeric", month: "long", year: "numeric" })}` : fmt(r.from, { month: "long", year: "numeric" });
    const h = head("Rekap waktu", `<form id="rkind">${chips("kind", "", [["week", "Minggu"], ["month", "Bulan"]], recap.kind)}</form>${btn("recapStep", "Sebelumnya", "text", 'data-n="-1"')}<span class="strong">${esc(label)}</span>${btn("recapStep", "Berikutnya", "text", 'data-n="1"', !!r && r.to >= S.today)}`);
    if (recap.error) return h + empty("Rekap tidak bisa dimuat", `${recap.error}. Sesi yang sedang berjalan tetap dihitung.`, btn("recapReload", "Muat ulang"));
    if (!r) return h + `<section class="panel stack wide"><p class="muted">Menghitung jam kerja</p>${'<div class="skel"></div>'.repeat(5)}</section>`;
    if (!r.total) return h + empty(week ? "Belum ada jam kerja di minggu ini" : "Belum ada jam kerja di bulan ini", "Jam kerja muncul di sini setelah Anda clock-in.", S.active ? "" : btn("nav", "Clock-in", "", 'data-view="today"'));
    const target = openWs().reduce((n, w) => n + w.targetMin * 60, 0);
    const rows = [...r.rows, ...openWs().filter(w => !r.rows.some(x => x.wsId === w.id)).map(w => ({ wsId: w.id, project: 0, todo: 0, adhoc: 0, none: 0, total: 0 }))];
    const cols = ["project", "todo", "adhoc", "none", "total"], sum = k => r.rows.reduce((n, x) => n + x[k], 0);
    return h + `<section class="panel stack" style="gap:16px"><div class="row end wrap"><h1>${dur(r.total)}</h1><span class="muted">${week ? (target ? `dari target ${dur(target)} minggu ini` : "tercatat minggu ini") : `tercatat bulan ini${target ? `. Garis tegak menandai target ${dur(target)} per minggu` : ""}`}</span></div>${week ? weekBars(r) : monthBars(r, target)}</section>
      <table><thead><tr><th>Workspace</th><th>Project</th><th>To-do</th><th>Adhoc</th><th>Tanpa tugas</th><th>Total</th>${week ? "<th>Target</th>" : ""}</tr></thead><tbody>${rows.map(x => `<tr><td><span class="sw" style="background:${color(x.wsId)}"></span>${esc(ws(x.wsId).name)}</td>${cols.map(k => `<td class="${k === "total" ? "strong" : ""}">${dur(x[k])}</td>`).join("")}${week ? `<td>${ws(x.wsId).targetMin ? hours(ws(x.wsId).targetMin) : ""}</td>` : ""}</tr>`).join("")}<tr><td>Semua workspace</td>${cols.map(k => `<td>${dur(sum(k))}</td>`).join("")}${week ? `<td>${target ? dur(target) : ""}</td>` : ""}</tr></tbody></table>`;
  },
};

function segBar(p, numbers) {
  const cur = p.milestones.findIndex(m => !m.doneAt);
  return `<span class="seg" role="img" aria-label="${p.progress}% selesai">${p.milestones.map((m, i) => `<div style="flex:${m.weight} 1 0" class="${m.doneAt ? "done" : i === cur ? "cur" : ""}" title="${i + 1}. ${esc(m.name)}"><i></i>${numbers ? `<small class="muted">${i + 1}</small>` : ""}</div>`).join("")}</span>`;
}

function activeView(title) {
  const a = S.active, ids = S.activeTime.map(x => x.taskId).filter(Boolean);
  const list = [...ids.map(task).filter(Boolean), ...S.tasks.filter(t => t.wsId === a.wsId && dueNow(t) && !ids.includes(t.id))];
  list.sort((x, y) => (y.id === a.taskId) - (x.id === a.taskId));
  const noTask = inSession(0) >= 60 ? `<li class="task"><span class="grow muted">Tanpa tugas</span><span class="num strong muted" data-run="0">${dur(inSession(0))}</span></li>` : "";
  return head(title, `<span class="muted">Clock-in ${clock(a.start)}, tercatat ${tick("worked")}</span>`)
    + `<section class="hero"><div class="row end wrap"><div class="grow"><div class="strong">${esc(ws(a.wsId).name)}</div><div class="row end">${tick("left", "display")}<span class="muted beside">tersisa sampai ${clock(a.plannedEnd)}</span></div></div><div class="row beside">${btn("mini", "Timer mini", "light")}${btn("extend", "Tambah jam", "light")}${btn("clockOut", "Clock-out", "light")}</div></div><div data-ruler>${ruler(activeSegs(), { mark: Math.min(now(), a.plannedEnd) })}</div></section>
    <div class="two"><section><div class="row"><h2 class="grow">Tugas sesi ini</h2><small class="muted">Waktu di sesi ini</small></div>${!a.taskId ? `<p class="muted" style="padding:8px 0">Timer berjalan tanpa tugas. Tekan Mulai pada tugas yang sedang Anda kerjakan.</p>` : ""}${list.length ? `<ul>${list.map(t => taskRow(t, { time: inSession(t.id), start: true })).join("")}${noTask}</ul>` : `<p class="muted">Belum ada tugas untuk hari ini di workspace ini.</p>`}</section>
    <form id="addAdhoc" class="stack" style="gap:16px" novalidate><h2>Ada permintaan mendadak?</h2>${field("Yang dikerjakan", `<input name="title" placeholder="Contoh: perbaiki banner promo" autocomplete="off">`)}<div><button class="btn alt">Catat adhoc</button></div><small class="muted">Timer pindah ke tugas ini. Tugas sebelumnya dijeda.</small></form></div>`;
}

function idleView(title) {
  const list = S.tasks.filter(dueNow), last = S.last?.wsId, first = openWs().find(w => w.id === last) ?? openWs()[0], mins = [60, 120, 180, 240];
  return head(title, tick("time", "muted")) + `<form id="clockin" class="panel clockin" novalidate>
    <fieldset class="stack" style="border:0;padding:0;min-width:0"><legend style="padding-bottom:8px"><h2>Bekerja di workspace mana?</h2></legend>${openWs().map(w => { const n = list.filter(t => t.wsId === w.id).length; return `<label class="choice"><input type="radio" name="ws" value="${w.id}" ${w.id === first.id ? "checked" : ""}><span class="stack tight"><span class="strong">${esc(w.name)}</span><small class="muted">${n ? `${n} tugas untuk hari ini` : "Belum ada tugas hari ini"}</small></span></label>`; }).join("")}</fieldset>
    <div class="stack" style="gap:16px"><h2>Berapa lama?</h2>${chips("min", "Durasi", mins.map(m => [m, `${m / 60} jam`]), first.defaultMin)}
    <div class="row">${field("Atau tentukan jam selesai", `<input type="time" name="end">`)}<div class="grow">${field("Mulai dengan tugas (opsional)", `<select name="task"></select>`)}</div></div><div id="preview"></div><p class="err" role="alert"></p><div><button class="btn" id="clockinBtn">Clock-in</button></div></div></form>
    <section><div class="row"><h2 class="grow">Direncanakan hari ini</h2><small class="muted">Estimasi</small></div>${list.length ? `<ul>${list.map(t => taskRow(t, { time: t.estMin ? hours(t.estMin) : "", meta: `${ws(t.wsId).name}, ${taskMeta(t)}` })).join("")}</ul>` : `<p class="muted">Belum ada tugas dengan tenggat hari ini. Tambahkan di To-do atau Kanban.</p>`}</section>`;
}

function doneView(title) {
  const l = S.last, ids = l.tasks.map(x => x.taskId), rest = S.tasks.filter(t => dueNow(t) && !ids.includes(t.id));
  return head(title, btn("again", "Clock-in lagi")) + `<section class="panel stack" style="gap:16px"><div class="row end wrap"><span class="display">${dur(l.end - l.start)}</span><span class="muted beside">tercatat di ${esc(ws(l.wsId).name)}, ${clock(l.start)} sampai ${clock(l.end)}</span></div>${ruler(S.todaySpans.map(s => ({ from: s.start, to: s.end, label: "Tercatat" })), { mark: l.end })}${l.note ? `<p>Catatan: ${esc(l.note)}</p>` : ""}</section>
    <section><h2>Yang dikerjakan</h2><ul>${l.tasks.map(x => task(x.taskId) ? taskRow(task(x.taskId), { time: x.sec }) : `<li class="task"><span class="grow muted">Tanpa tugas</span><span class="num strong muted">${dur(x.sec)}</span></li>`).join("")}</ul></section>
    ${rest.length ? `<section><h2>Belum dikerjakan</h2><ul>${rest.map(t => taskRow(t, { time: t.estMin ? hours(t.estMin) : "", meta: `${ws(t.wsId).name}, ${taskMeta(t)}` })).join("")}</ul></section>` : ""}`;
}

function weekBars(r) {
  const seg = r.buckets.flatMap(b => b.segs), lo = Math.min(8, ...seg.map(s => Math.floor(s.from / 60))), hi = Math.max(18, ...seg.map(s => Math.ceil(s.to / 60)));
  const x = m => ((m / 60 - lo) / (hi - lo) * 100).toFixed(2), step = hi - lo > 14 ? 4 : 2, ticks = [];
  for (let v = lo; v < hi; v += step) if (hi - v >= step / 2 || v === lo) ticks.push(v);
  ticks.push(hi);
  return `<div class="bars"><small class="muted">Hari</small><div class="axis">${ticks.map(v => `<span style="left:${x(v * 60)}%">${String(v).padStart(2, "0")}.00</span>`).join("")}</div><small class="muted right">Total</small>${r.buckets.map(b => `<span>${fmt(b.from, { weekday: "long" })}</span><div class="bar">${b.segs.map(s => `<i title="${esc(ws(s.wsId).name)}" style="left:${x(s.from)}%;width:${(x(s.to) - x(s.from)).toFixed(2)}%;background:${color(s.wsId)}"></i>`).join("")}</div><span class="num right ${b.total ? "strong" : "muted"}">${dur(b.total)}</span>`).join("")}</div>`;
}

function monthBars(r, target) {
  const max = Math.max(target, ...r.buckets.map(b => b.total));
  return `<div class="bars">${r.buckets.map(b => { let at = 0; return `<span>${fmt(b.from, { day: "numeric" })} sampai ${fmt(b.to, { day: "numeric" })}</span><div class="bar">${b.perWs.map(w => { const s = `<i title="${esc(ws(w.wsId).name)}: ${dur(w.sec)}" style="left:${at / max * 100}%;width:${w.sec / max * 100}%;background:${color(w.wsId)}"></i>`; at += w.sec; return s; }).join("")}${target ? `<b style="left:calc(${target / max * 100}% - 2px)"></b>` : ""}</div><span class="num right ${b.total ? "strong" : "muted"}">${dur(b.total)}</span>`; }).join("")}</div>`;
}

async function loadRecap(kind = recap.kind, anchor = recap.anchor) {
  const seq = ++recap.seq;
  Object.assign(recap, { kind, anchor, data: null, error: "" });
  try {
    const data = await api.Recap(kind, anchor);
    if (seq === recap.seq) recap.data = data;
  } catch (e) {
    if (seq === recap.seq) recap.error = errText(e);
  }
  if (seq === recap.seq && (view.name === "recap" || (view.name === "adhoc" && !$("#main :focus")))) render();
}

// ---- Dialog ----

function dialog(html, { onSubmit, locked = false } = {}) {
  const d = $("#dlg");
  d.innerHTML = html;
  d.onSubmit = onSubmit;
  d.locked = locked;
  if (!d.open) d.showModal();
  ($("[autofocus]", d) ?? $("button", d))?.focus();
}

function closeDialog() {
  lock = null;
  $("#dlg").close();
  $("#dlg").innerHTML = "";
}

const dlgHead = (title, text = "") => `<div class="stack"><h1 id="dlg-title">${title}</h1>${text ? `<p class="muted">${text}</p>` : ""}</div>`;
const dlgErr = '<p class="err" role="alert"></p>';
const EXT = [["30", "30 menit"], ["60", "1 jam"], ["120", "2 jam"]];

// Jam selesai habis: dialog ini tidak bisa ditutup sampai pengguna memilih.
function showLock(force) {
  const a = S.active, kind = now() - a.plannedEnd >= LATE ? "late" : "fresh";
  if (lock === "summary" || (lock === kind && !force)) return;
  lock = kind;
  if (document.body.classList.contains("mini")) ACT.full();
  $("#warn").hidden = true;
  const w = esc(ws(a.wsId).name), end = clock(a.plannedEnd);
  if (kind === "fresh") {
    dialog(`<div class="band"><span class="num">${end}</span><span>Jam kerja habis</span></div><form novalidate>${dlgHead("Clock-out sekarang atau tambah jam?", `Sesi ${dur(a.plannedEnd - a.start)} di ${w} sudah selesai. Aplikasi terkunci sampai Anda memilih.`)}
      ${btn("summary", `Clock-out jam ${end}`, "", "autofocus")}<hr><div class="stack" style="gap:12px"><h2>Masih ada yang harus diselesaikan?</h2>${chips("ext", "Tambah", EXT, 60)}<div><button class="btn alt" id="extBtn"></button></div></div>${dlgErr}<small class="muted">Waktu sesudah ${end} belum dihitung sampai Anda memilih.</small></form>`,
      { locked: true, onSubmit: f => act(() => api.Extend(a.plannedEnd + f.ext * 60, true), closeDialog) });
  } else {
    dialog(`<div class="band">${tick("time")}${tick("late")}</div><form novalidate>${dlgHead(tick("gapAsk"), `Sesi di ${w} berakhir jam ${end} dan belum ada pilihan. Aplikasi terkunci sampai Anda memilih.`)}
      ${ruler([{ from: a.start, to: a.plannedEnd, label: "Tercatat" }, { from: a.plannedEnd, to: now(), kind: "late", label: "Belum dikonfirmasi" }], { mark: now() })}
      <div class="stack"><label class="choice"><input type="radio" name="gap" value="" checked autofocus><span class="stack tight"><span class="strong">Tidak, selesai jam ${end}</span><small class="muted">Tercatat ${dur(a.plannedEnd - a.start)}</small></span></label>
      <label class="choice"><input type="radio" name="gap" value="1"><span class="stack tight">${tick("gapYes", "strong")}<small class="muted">${tick("gapTotal")}</small></span></label></div>
      <div>${btn("summary", "Lanjut clock-out")}</div><hr><div class="stack" style="gap:12px"><h2>Masih bekerja?</h2>${chips("ext", "Tambah dari sekarang", EXT, 60)}<div><button class="btn alt" id="extBtn"></button></div></div>${dlgErr}</form>`,
      { locked: true, onSubmit: f => act(() => api.Extend(now() + f.ext * 60, !!f.gap), closeDialog) });
  }
  previewExt();
}

const extBase = () => lock === "late" ? now() : S.active.plannedEnd;

function previewExt() {
  const b = $("#extBtn"), c = $("#dlg [name=ext]:checked"), t = $("#dlg [name=end]");
  if (!b) return;
  const end = t?.value ? endFrom(t.value, S.active.plannedEnd) : extBase() + (c?.value ?? 60) * 60;
  b.textContent = t?.value ? `Tambah sampai ${clock(end)}` : `Tambah ${c.parentElement.textContent}, sampai ${clock(end)}`;
  return end;
}

// Jam yang sudah lewat berarti besok.
function endFrom(hhmm, after = now()) {
  const [h, m] = hhmm.split(":").map(Number), d = new Date(after * 1000);
  d.setHours(h, m, 0, 0);
  if (d.getTime() / 1000 <= after) d.setDate(d.getDate() + 1);
  return Math.floor(d.getTime() / 1000);
}

function summary() {
  const a = S.active, late = expired(), gap = late && $("#dlg [name=gap]:checked")?.value === "1";
  const end = late && !gap ? a.plannedEnd : now(), extra = gap ? now() - a.plannedEnd : 0;
  const early = a.plannedEnd - now();
  if (late) lock = "summary";
  dialog(`<form novalidate><div class="row top"><div class="grow">${dlgHead("Ringkasan sesi", `${esc(ws(a.wsId).name)}, ${clock(a.start)} sampai ${clock(end)}${early >= 60 ? `, lebih awal ${dur(early)}` : ""}`)}</div><span class="num strong" style="font-size:24px;line-height:30px;color:var(--primary)">${dur(end - a.start)}</span></div>
    <ul class="list">${S.activeTime.map(x => { const t = task(x.taskId), sec = inSession(x.taskId) + (x.taskId === a.taskId ? extra : 0); return t ? `<li class="task"><label class="row grow" style="gap:12px"><input type="checkbox" name="done" value="${t.id}" ${t.stage === "done" ? "checked disabled" : ""}><span class="stack tight grow"><span>${esc(t.title)}</span><small class="muted">${esc(taskMeta(t))}</small></span></label><span class="num strong muted">${dur(sec)}</span></li>` : `<li class="task"><span class="grow muted">Tanpa tugas</span><span class="num strong muted">${dur(sec)}</span></li>`; }).join("")}</ul>
    <small class="muted">Centang tugas yang sudah selesai. Sisanya tetap ada di daftar Anda.</small>${field("Catatan (opsional)", `<textarea name="note" rows="2" placeholder="Contoh: menunggu masukan klien"></textarea>`)}${dlgErr}
    <div class="row"><button class="btn" autofocus>Simpan dan clock-out</button>${btn(late ? "backToLock" : "close", "Kembali", "text")}</div></form>`,
    { locked: late, onSubmit: () => act(() => api.ClockOut(!!gap, $("#dlg [name=note]").value.trim(), $$("#dlg [name=done]:checked:not(:disabled)").map(x => +x.value)), () => { closeDialog(); again = false; if (view.name === "recap") loadRecap(); }) });
}

function confirmBox(title, text, label, fn, extra = "") {
  dialog(`<form novalidate>${dlgHead(esc(title), esc(text))}${extra}${dlgErr}<div class="row"><button class="btn" autofocus>${esc(label)}</button>${btn("close", "Batal", "text")}</div></form>`, { onSubmit: () => act(fn, closeDialog) });
}

function wsDialog(w) {
  dialog(`<form novalidate>${dlgHead(w ? "Ubah workspace" : "Tambah workspace", w ? "" : "Jam kerja, project, dan tugas dicatat terpisah untuk tiap workspace.")}${field("Nama workspace", `<input name="name" value="${esc(w?.name)}" placeholder="Contoh: nama instansi atau klien" autocomplete="off" autofocus>`)}${field("Target jam per minggu (opsional)", `<input type="number" name="target" min="0" max="168" step="0.5" value="${w?.targetMin ? w.targetMin / 60 : ""}" placeholder="Contoh: 16">`)}${chips("def", "Durasi sesi bawaan", [60, 120, 180, 240].map(m => [m, `${m / 60} jam`]), w?.defaultMin ?? 180)}${dlgErr}
    <div class="row"><button class="btn">Simpan workspace</button>${btn("close", "Batal", "text")}<span class="grow"></span>${w ? btn("archiveWs", "Arsipkan", "danger", `data-id="${w.id}"`) : ""}</div></form>`,
    { onSubmit: f => act(() => api.SaveWorkspace({ id: w?.id ?? 0, name: f.name, targetMin: Math.round((+f.target || 0) * 60), defaultMin: +f.def }), closeDialog) });
}

const msOptions = pid => [[0, "Tanpa milestone"], ...(project(pid)?.milestones ?? []).map((m, i) => [m.id, `${i + 1}. ${m.name}`])];

// Satu dialog untuk kartu baru, ubah kartu, ubah to-do, dan ubah adhoc.
async function taskDialog(t, isNew = false) {
  const card = t.kind === "card", projects = S.projects.filter(p => isNew && !t.lockWs ? true : p.wsId === t.wsId);
  let log = [];
  if (!isNew) try { log = await api.TaskLog(t.id); } catch (e) { say(errText(e)); return; }
  const canRun = !isNew && S.active && !expired() && S.active.wsId === t.wsId && t.stage !== "done", on = S.active?.taskId === t.id;
  const cur = card && isNew ? project(t.projectId)?.milestones.find(m => !m.doneAt)?.id ?? 0 : t.milestoneId;
  dialog(`<form novalidate>${dlgHead(isNew ? "Tambah kartu" : card ? "Detail kartu" : `Ubah ${KIND[t.kind].toLowerCase()}`)}
    ${field("Judul", `<input name="title" value="${esc(t.title)}" placeholder="Apa yang perlu dikerjakan?" autocomplete="off" ${isNew ? "autofocus" : ""}>`)}
    ${card ? `<div class="row">${`<div class="grow">${field("Project", `<select name="projectId">${options(projects.map(p => [p.id, p.name]), t.projectId)}</select>`)}</div>`}<div class="grow">${field("Milestone", `<select name="milestoneId">${options(msOptions(t.projectId), cur)}</select>`)}</div></div>` : ""}
    <div class="row"><div class="grow">${field("Estimasi (jam)", `<input type="number" name="est" min="0" step="0.25" value="${t.estMin ? t.estMin / 60 : ""}" placeholder="Contoh: 2">`)}</div><div class="grow">${field("Tenggat", `<input type="date" name="due" value="${t.due}">`)}</div>${isNew ? "" : `<div class="grow">${field("Tahap", `<select name="stage">${options(card ? STAGES : [["plan", "Belum mulai"], ["doing", "Dikerjakan"], ["done", "Selesai"]], t.stage)}</select>`)}</div>`}</div>
    ${t.kind === "adhoc" ? field("Diminta oleh", `<input name="requester" value="${esc(t.requester)}" autocomplete="off">`) : ""}
    ${!isNew && card ? `<div class="stack"><h2>Langkah</h2><ul class="list" id="steps">${stepRows(t)}</ul><div class="row"><input id="newStep" placeholder="Tambah langkah" aria-label="Langkah baru" autocomplete="off">${btn("addStep", "Tambah", "alt", `data-id="${t.id}"`)}</div></div>` : ""}
    ${log.length ? `<div><h2>Waktu per sesi</h2><ul class="list">${log.slice().reverse().map(x => `<li class="row" style="padding:8px 0;border-bottom:1px solid var(--border)"><span style="width:120px">${dateOf(x.start) === S.today ? "Hari ini" : dmy(dateOf(x.start))}</span><span class="grow muted">${clock(x.start)} sampai ${on && x === log.at(-1) ? "sekarang" : clock(x.end)}</span><span class="strong num">${dur(x.end - x.start)}</span></li>`).join("")}</ul></div>` : ""}${dlgErr}
    <div class="row"><button class="btn">${isNew ? "Simpan kartu" : "Simpan perubahan"}</button>${canRun ? (on ? btn("pause", "Jeda timer", "alt") : btn("start", "Mulai timer", "alt", `data-id="${t.id}"`)) : ""}${btn("close", isNew ? "Batal" : "Tutup", "text")}<span class="grow"></span>${isNew ? "" : btn("del", "Hapus", "danger", `data-id="${t.id}"`)}</div></form>`,
    { onSubmit: f => act(async () => {
      const id = await api.SaveTask({ id: t.id ?? 0, wsId: t.wsId ?? 0, kind: t.kind, projectId: +f.projectId || 0, milestoneId: +f.milestoneId || 0, title: f.title, estMin: Math.round((+f.est || 0) * 60), due: f.due ?? "", requester: f.requester ?? t.requester ?? "", stage: "", createdAt: 0, doneAt: 0, sec: 0, steps: [] });
      if (f.stage && f.stage !== t.stage) await api.SetStage(id, f.stage);
      if (card) kanbanProject = +f.projectId;
    }, closeDialog) });
}

const stepRows = t => t.steps.map(x => `<li class="row" style="min-height:36px"><label class="row grow"><input type="checkbox" data-act="step" data-id="${x.id}" ${x.done ? "checked" : ""}><span class="grow ${x.done ? "muted" : ""}">${esc(x.title)}</span></label><button type="button" class="btn text slim" data-act="delStep" data-id="${x.id}" data-task="${t.id}" aria-label="Hapus langkah ${esc(x.title)}">×</button></li>`).join("");

// ---- Formulir project ----

const even = n => Array.from({ length: n }, (_, i) => Math.floor(100 / n) + (i < 100 % n ? 1 : 0));

function setCount(n) {
  const ms = view.form.milestones;
  while (ms.length > n) ms.pop();
  while (ms.length < n) ms.push({ id: 0, name: "", weight: 0, due: "", doneAt: 0, sec: 0 });
  even(n).forEach((w, i) => { ms[i].weight = w; });
}

function openForm(p) {
  openPage("projectForm", { form: p ? structuredClone(p) : { id: 0, wsId: S.active?.wsId ?? openWs()[0].id, name: "", due: "", milestones: [], progress: 0, sec: 0 } });
  if (!p) { setCount(10); render(); }
  showWeight();
  $("#pform [name=name]").focus();
}

function showWeight() {
  const el = $("#wsum");
  if (!el) return;
  const n = view.form.milestones.reduce((s, m) => s + (+m.weight || 0), 0);
  el.textContent = `${n}%`;
  el.style.color = n === 100 ? "var(--primary)" : "var(--warn)";
}

// ---- Clock-in ----

function previewClockIn() {
  const f = $("#clockin"), t = now(), wsId = +f.ws.value;
  const end = f.end.value ? endFrom(f.end.value) : t + (+f.min.value || 180) * 60;
  if (f.task.dataset.owner !== String(wsId)) {
    f.task.dataset.owner = wsId;
    f.task.innerHTML = options([[0, "Pilih nanti"], ...S.tasks.filter(x => x.wsId === wsId && x.stage !== "done" && visible(x)).map(x => [x.id, `${x.title} (${KIND[x.kind]})`])], 0);
  }
  const besok = dateOf(end) !== S.today ? " besok" : "";
  $("#preview").innerHTML = ruler([...S.todaySpans.map(s => ({ from: s.start, to: s.end, label: "Tercatat" })), { from: t, to: end, kind: "plan", label: "Rencana" }], { mark: t });
  $("#clockinBtn").textContent = `Clock-in sampai ${clock(end)}${besok}`;
  return { wsId, end, task: +f.task.value };
}

// ---- Aksi ----

const ACT = {
  nav: d => openPage(d.view),
  close: closeDialog,
  newWs: () => wsDialog(),
  editWs: d => wsDialog(ws(+d.id)),
  archiveWs: d => confirmBox(`Arsipkan ${ws(+d.id).name}?`, "Workspace, project, dan tugasnya hilang dari daftar. Jam yang sudah tercatat tetap muncul di rekap. Ini belum bisa dibatalkan dari aplikasi.", "Arsipkan", () => api.ArchiveWorkspace(+d.id)),
  again: () => { again = true; render(); },
  extend() {
    lock = null;
    dialog(`<form novalidate>${dlgHead("Tambah jam kerja", `Sesi ${esc(ws(S.active.wsId).name)} saat ini selesai jam ${clock(S.active.plannedEnd)}.`)}${chips("ext", "Tambah", EXT, 60)}${field("Atau tentukan jam selesai", `<input type="time" name="end">`)}${dlgErr}<div class="row"><button class="btn" id="extBtn" autofocus></button>${btn("close", "Batal", "text")}</div></form>`,
      { onSubmit: () => { const end = previewExt(); return act(() => api.Extend(end, true), () => { closeDialog(); $("#warn").hidden = true; }); } });
    previewExt();
  },
  clockOut: () => { if (document.body.classList.contains("mini")) ACT.full(); summary(); },
  summary,
  backToLock: () => { lock = null; showLock(true); },
  dismiss: () => { $("#warn").hidden = true; },
  start: d => act(() => api.StartTask(+d.id), closeDialog),
  pause: () => act(() => api.StartTask(0), closeDialog),
  toggle: (d, el) => act(() => api.SetStage(+d.id, el.checked ? "done" : "plan")),
  edit: d => taskDialog(task(+d.id)),
  del: d => confirmBox(`Hapus ${taskName(+d.id)}?`, "Tugas ini dihapus permanen. Jam yang sudah tercatat tetap ada di rekap sebagai tanpa tugas.", "Hapus tugas", () => api.DeleteTask(+d.id)),
  step: async (d, el) => { await act(() => api.SetStep(+d.id, el.checked)); },
  async addStep(d) { const i = $("#newStep"); if (await act(() => api.AddStep(+d.id, i.value))) { i.value = ""; $("#steps").innerHTML = stepRows(task(+d.id)); i.focus(); } },
  async delStep(d) { if (await act(() => api.DeleteStep(+d.id))) $("#steps").innerHTML = stepRows(task(+d.task)); },
  newCard: () => taskDialog({ kind: "card", title: "", projectId: kanbanProject, due: "", steps: [] }, true),
  toCard(d) { const t = task(+d.id), p = S.projects.find(x => x.wsId === t.wsId); taskDialog({ kind: "card", title: t.title, projectId: p.id, wsId: t.wsId, lockWs: true, due: "", steps: [] }, true); },
  newProject: () => openForm(),
  editProject: d => openForm(project(+d.id)),
  cancelProject: () => view.form.id ? openPage("project", { id: view.form.id }) : openPage("projects"),
  openProject: d => openPage("project", { id: +d.id }),
  openKanban: d => { kanbanProject = +d.id; openPage("kanban"); },
  archiveProject: d => confirmBox("Arsipkan project ini?", "Project dan papan Kanban-nya hilang dari daftar. Jam yang sudah tercatat tetap muncul di rekap. Ini belum bisa dibatalkan dari aplikasi.", "Arsipkan", async () => { await api.ArchiveProject(+d.id); view = { name: "projects" }; }),
  addMs() { view.form.milestones.push({ id: 0, name: "", weight: 0, due: "", doneAt: 0, sec: 0 }); ACT.evenMs(); $$("[data-m=name]").at(-1).focus(); },
  dropMs(d) { view.form.milestones.splice(+d.i, 1); ACT.evenMs(); },
  evenMs() { setCount(view.form.milestones.length); render(); showWeight(); },
  milestone(d, el) {
    const p = project(view.id), i = p.milestones.findIndex(m => m.id === +d.id), m = p.milestones[i], done = el.checked;
    el.checked = !done; // berubah hanya setelah dikonfirmasi
    const open = S.tasks.filter(t => t.milestoneId === m.id && t.stage !== "done").length, to = p.progress + (done ? m.weight : -m.weight);
    confirmBox(done ? `Tandai milestone ${i + 1} selesai?` : `Batalkan milestone ${i + 1}?`, `${m.name}, ${dur(m.sec)} tercatat.`, done ? "Tandai selesai" : "Batalkan selesai", () => api.SetMilestoneDone(m.id, done),
      `<div class="stack"><div class="row"><span class="muted strong">${p.progress}%</span><span class="muted">menjadi</span><h1 style="color:var(--primary)">${to}%</h1></div>${segBar({ progress: to, milestones: p.milestones.map(x => x === m ? { ...x, doneAt: done ? 1 : 0 } : x) })}</div>${done && open ? `<p class="err">${open} kartu di milestone ini belum selesai. Kartu tetap ada di Kanban.</p>` : ""}`);
  },
  recapReload: () => { loadRecap(); render(); },
  recapStep(d) {
    const n = +d.n, a = day(recap.anchor);
    recap.anchor = recap.kind === "week" ? addDays(recap.anchor, 7 * n) : ymd(new Date(a.getFullYear(), a.getMonth() + n, 1));
    loadRecap();
  },
  mini: () => { document.body.classList.add("mini"); win.Mini(true); },
  full: () => { document.body.classList.remove("mini"); win.Mini(false); },
  quit: () => win.Quit(),
};

document.addEventListener("click", e => {
  const el = e.target.closest("[data-act]");
  if (!el || el.disabled) return;
  ACT[el.dataset.act](el.dataset, el);
});

document.addEventListener("submit", e => {
  e.preventDefault();
  const f = e.target, v = Object.fromEntries(new FormData(f));
  if (f.closest("#dlg")) { $("#dlg").onSubmit?.(v); return; }
  if (f.id === "clockin") { const c = previewClockIn(); act(() => api.ClockIn(c.wsId, c.end, c.task), () => { again = false; }); }
  if (f.id === "addTodo") act(() => api.SaveTask({ id: 0, wsId: +v.wsId, kind: "todo", projectId: 0, milestoneId: 0, title: v.title, stage: "", estMin: 0, due: v.due, requester: "", createdAt: 0, doneAt: 0, sec: 0, steps: [] })).then(ok => ok && $("#addTodo [name=title]").focus());
  if (f.id === "addAdhoc") act(() => api.StartAdhoc(v.title, v.requester ?? ""));
  if (f.id === "pform") {
    const p = { ...view.form, name: v.name, wsId: +(v.wsId ?? view.form.wsId), due: v.due, milestones: view.form.milestones.map(m => ({ ...m, weight: Math.round(+m.weight) || 0 })) };
    let id;
    (async () => {
      try { id = await api.SaveProject(p); await load(); } catch (x) { $("#pform .err").textContent = errText(x); $("#main").scrollTop = 0; return; }
      openPage("project", { id });
    })();
  }
});

document.addEventListener("input", e => {
  const el = e.target;
  if (el.closest("#clockin")) { if (el.name === "min") $("#clockin").end.value = ""; previewClockIn(); }
  if (el.closest("#dlg") && (el.name === "ext" || el.name === "end")) { if (el.name === "ext" && $("#dlg [name=end]")) $("#dlg [name=end]").value = ""; previewExt(); }
  if (el.closest("#pform")) {
    if (el.dataset.m) { view.form.milestones[+el.dataset.i][el.dataset.m] = el.value; showWeight(); }
    else if (el.name === "count") { setCount(+el.value); render(); showWeight(); $(`#pform [name=count][value="${el.value}"]`)?.focus(); }
    else view.form[el.name] = el.name === "wsId" ? +el.value : el.value;
  }
});

document.addEventListener("change", e => {
  const el = e.target;
  if (el.name === "ws" && el.closest("#clockin")) { const c = $(`#clockin [name=min][value="${ws(+el.value).defaultMin}"]`); if (c) c.checked = true; previewClockIn(); }
  if (el.id === "kpick") { kanbanProject = +el.value; render(); $("#kpick").focus(); }
  if (el.name === "kind" && el.closest("#rkind")) { loadRecap(el.value, S.today); }
  if (el.name === "projectId" && el.closest("#dlg")) $("#dlg [name=milestoneId]").innerHTML = options(msOptions(+el.value), 0);
});

// Kartu bisa digeser dengan mouse. Dengan keyboard, tahap diubah dari detail kartu.
let dragged = 0;
document.addEventListener("dragstart", e => { const c = e.target.closest?.(".card"); if (c) { dragged = +c.dataset.id; e.dataTransfer.effectAllowed = "move"; e.dataTransfer.setData("text/plain", c.dataset.id); } });
document.addEventListener("dragover", e => { const c = e.target.closest?.(".col"); $$(".col.over").forEach(x => x !== c && x.classList.remove("over")); if (c && dragged) { e.preventDefault(); c.classList.add("over"); } });
document.addEventListener("drop", e => { const c = e.target.closest?.(".col"); if (!c || !dragged) return; e.preventDefault(); const id = dragged; dragged = 0; if (task(id).stage !== c.dataset.stage) act(() => api.SetStage(id, c.dataset.stage)); });
document.addEventListener("dragend", () => { dragged = 0; $$(".col.over").forEach(x => x.classList.remove("over")); });

document.addEventListener("keydown", e => {
  if (e.target.id === "newStep" && e.key === "Enter") { e.preventDefault(); $("#dlg [data-act=addStep]").click(); return; }
  if ($("#dlg").open) { if (e.key === "Escape" && $("#dlg").locked) e.preventDefault(); return; }
  if (e.ctrlKey && !e.altKey && !e.shiftKey && NAV[e.key - 1] && !document.body.classList.contains("mini")) { e.preventDefault(); openPage(NAV[e.key - 1][0]); }
});

$("#dlg").addEventListener("cancel", e => { e.preventDefault(); if (!$("#dlg").locked) closeDialog(); });
// WebView bisa menutup paksa dialog bila Escape ditekan dua kali. Buka lagi bila masih terkunci.
$("#dlg").addEventListener("close", () => { if (S?.active && expired()) { lock = null; showLock(true); } });

window.runtime.EventsOn("signal", async kind => {
  await load();
  onTick();
  if (kind === "warn" && S.active && !expired()) {
    const el = $("#warn");
    el.innerHTML = `<div class="stack tight"><h2>Sesi berakhir ${left(S.active.plannedEnd - now())} lagi</h2><p>${esc(ws(S.active.wsId).name)} selesai jam ${clock(S.active.plannedEnd)}. Simpan pekerjaan Anda, atau tambah jam sekarang.</p></div><div class="row">${btn("extend", "Tambah jam")}${btn("dismiss", `Selesai jam ${clock(S.active.plannedEnd)}`, "alt")}</div>`;
    el.hidden = false;
  }
});

window.runtime.EventsOn("closing", () => {
  if (!S.active || expired()) return;
  document.body.classList.remove("mini");
  dialog(`<form novalidate>${dlgHead("Sesi masih berjalan", `Jika aplikasi ditutup, sesi ${esc(ws(S.active.wsId).name)} tetap tersimpan sampai jam ${clock(S.active.plannedEnd)}, tetapi pengingatnya tidak muncul.`)}${dlgErr}<div class="row">${btn("summary", "Clock-out dulu", "", "autofocus")}${btn("quit", "Tutup aplikasi", "alt")}${btn("close", "Batal", "text")}</div></form>`);
});

(async () => {
  try {
    await load();
    render();
    setInterval(onTick, 1000);
  } catch (e) {
    $("#main").innerHTML = empty("Data tidak bisa dibuka", errText(e), `<button class="btn" onclick="location.reload()">Coba lagi</button>`);
  }
})();
