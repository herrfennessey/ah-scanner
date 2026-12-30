"use strict";

const $ = (s, el = document) => el.querySelector(s);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const QUALITY = ["Poor", "Common", "Uncommon", "Rare", "Epic", "Legendary"];

const store = {
  get(k, d) { try { const v = localStorage.getItem(k); return v === null ? d : JSON.parse(v); } catch { return d; } },
  set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* private mode */ } },
};

const state = {
  houses: [],
  house: store.get("house", ""),
  q: "", cls: "", quality: new Set(store.get("quality", [])),
  reqMin: "", reqMax: "", ilMin: "", ilMax: "", minSold: "",
  sort: "value", dir: "desc", offset: 0, rows: [], total: 0,
  range: store.get("range", "7d"),
};

async function api(path, method = "GET", body) {
  const r = await fetch(path, body === undefined ? { method } : { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  const j = await r.json().catch(() => ({ error: `HTTP ${r.status}` }));
  if (!r.ok || j.error) throw new Error(j.error || `HTTP ${r.status}`);
  return j;
}

/* formatting */
function money(c, { zero = "—" } = {}) {
  if (!c) return `<span class="none">${zero}</span>`;
  const neg = c < 0; c = Math.abs(Math.round(c));
  const g = Math.floor(c / 10000), s = Math.floor((c % 10000) / 100), cp = c % 100;
  const parts = [];
  if (g) parts.push(`<span class="g">${g.toLocaleString("en-GB")}<i></i></span>`);
  if (s || (g && cp)) parts.push(`<span class="s">${s}<i></i></span>`);
  if (!g && cp) parts.push(`<span class="c">${cp}<i></i></span>`);
  if (g >= 100) parts.splice(1); // big prices: gold only, like the in-game tooltip
  return `<span class="money">${neg ? "−" : ""}${parts.join("")}</span>`;
}
// moneyExact shows every denomination, for prices to type in: money() rounds big ones.
function moneyExact(c) {
  if (!c) return money(c);
  const neg = c < 0; c = Math.abs(Math.round(c));
  const g = Math.floor(c / 10000), s = Math.floor((c % 10000) / 100), cp = c % 100;
  const parts = [];
  if (g) parts.push(`<span class="g">${g.toLocaleString("en-GB")}<i></i></span>`);
  if (g || s) parts.push(`<span class="s">${s}<i></i></span>`);
  parts.push(`<span class="c">${cp}<i></i></span>`);
  return `<span class="money">${neg ? "−" : ""}${parts.join("")}</span>`;
}
const num = (v) => v == null ? "—" : v >= 100 ? Math.round(v).toLocaleString("en-GB") : v >= 10 ? v.toFixed(0) : v === 0 ? "0" : v < 0.1 ? "<0.1" : v.toFixed(1);
const count = (v) => v == null ? "—" : Math.round(v).toLocaleString("en-GB");
const pct = (v) => v == null || v < 0 ? "—" : `${Math.round(v * 100)}%`;
const range = (est, lo, hi) => `${num(est)} <span class="sub-num">${num(lo)}–${num(hi)}</span>`;
function ago(unix) {
  if (!unix) return "never";
  const m = Math.round((Date.now() / 1000 - unix) / 60);
  if (m < 1) return "just now";
  if (m < 60) return `${m} min ago`;
  const h = Math.round(m / 60);
  return h < 48 ? `${h} h ago` : `${Math.round(h / 24)} days ago`;
}
const berlin = new Intl.DateTimeFormat("en-GB", { timeZone: "Europe/Berlin", weekday: "short", day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
function change(v) {
  if (v == null) return `<span class="badge flat">—</span>`;
  if (Math.abs(v) < 0.005) return `<span class="badge flat">0.0%</span>`;
  return `<span class="badge ${v > 0 ? "up" : "down"}">${v > 0 ? "▲" : "▼"} ${Math.abs(v * 100).toFixed(1)}%</span>`;
}
function icon(row, big) {
  const style = row.icon ? ` style="background-image:url('${esc(row.icon)}')"` : "";
  // Icons with an item id show the in-game tooltip on hover, focus or tap (itemTip below).
  const tipAttrs = row.id ? ` data-tip-item="${esc(row.id)}"${row.variant ? ` data-tip-variant="${esc(row.variant)}"` : ""} tabindex="0" role="img" aria-label="${esc(row.name || "Item")}: show details"` : ` aria-hidden="true"`;
  return `<span class="icon ${big ? "big" : ""} q${row.quality ?? 1}"${style}${tipAttrs}></span>`;
}
// Faction crests are the game's own icons (honor currency), from Blizzard's icon server like the
// item icons; Blackwater (neutral) has none, so it keeps a drawn coin.
const CREST_ICON = { horde: "pvpcurrency-honor-horde", alliance: "pvpcurrency-honor-alliance" };
function crest(faction) {
  if (CREST_ICON[faction]) return `<img class="crest crest-img" src="https://render.worldofwarcraft.com/icons/56/${CREST_ICON[faction]}.jpg" alt="" aria-hidden="true">`;
  return `<svg class="crest" viewBox="0 0 32 32" aria-hidden="true"><circle cx="16" cy="16" r="15" fill="#2a2110" stroke="#8a6a2a"/><circle cx="16" cy="16" r="9.5" fill="#d8b25c"/><circle cx="16" cy="16" r="6" fill="none" stroke="#7a5a1c" stroke-width="1.6"/></svg>`;
}
const factionName = (f) => f ? f[0].toUpperCase() + f.slice(1) : "";

/* tooltip */
const tip = $("#tooltip");
function showTip(html, ev) {
  tip.innerHTML = html; tip.hidden = false;
  const r = tip.getBoundingClientRect();
  let x = ev.clientX + 14, y = ev.clientY + 14;
  if (x + r.width > innerWidth - 8) x = ev.clientX - r.width - 14;
  if (y + r.height > innerHeight - 8) y = ev.clientY - r.height - 14;
  tip.style.left = `${x}px`; tip.style.top = `${y}px`;
}
const hideTip = () => { tip.hidden = true; tip.classList.remove("item-tip"); };

/* market hint: hold or chase (odds from a backtest, see internal/report/hint.go) */
function hintCopy(h) {
  if (!h) return null;
  const x = `${h.ratio.toFixed(h.ratio >= 10 ? 0 : 1)}×`;
  switch (h.kind) {
    case "sell": return { label: "Sell now", short: `${x} its usual price`,
      body: `Priced ${x} its usual level${h.piling ? ", and listings are piling up" : ""}. ${pct(h.odds)} of the time a price this stretched fell 10% or more within 12 hours. List at the cheapest price now, or undercut quickly.` };
    case "chase": return { label: "Chase it", short: "falling, listings piling up",
      body: `The price is dropping while listings pile up. ${pct(h.odds)} of the time it fell another 10% or more within 12 hours. Undercut quickly, or sell now.` };
    case "hold": return { label: "Hold", short: "steady at its usual price",
      body: `Steady at its usual price. ${pct(h.odds)} of the time it stayed within 10% over the next 12 hours. Post once at the cheapest price and check back later; reposting buys little.` };
    case "slow": return { label: "Slow", short: h.clear_days ? `~${num(h.clear_days)} days to sell what's listed` : "no recent sales",
      body: `${h.clear_days ? `What's listed would take about ${num(h.clear_days)} days to sell at the recent rate.` : "No certain sales recently, with stock listed."} Each cancel loses a deposit: post once, or skip it.` };
  }
  return null;
}

/* item tooltips: Blizzard's preview_item rendered like the in-game tooltip */
const QUALITY_TYPES = ["POOR", "COMMON", "UNCOMMON", "RARE", "EPIC", "LEGENDARY"];
const qualityOf = (q) => Math.max(0, QUALITY_TYPES.indexOf(q?.type));
const ds = (o) => o?.display_string || o?.display?.display_string || "";
const rgb = (c) => c ? `rgb(${c.r},${c.g},${c.b})` : "";
function previewLines(p) {
  const out = [];
  const line = (text, cls = "", style = "") => text && out.push(`<div class="tl ${cls}"${style ? ` style="color:${style}"` : ""}>${esc(text)}</div>`);
  line(p.level?.display_string, "tl-ilvl");
  line(p.binding?.name);
  line(p.unique_equipped);
  const slot = p.inventory_type?.type !== "NON_EQUIP" ? p.inventory_type?.name : "";
  const sub = p.is_subclass_hidden ? "" : p.item_subclass?.name;
  if (slot || sub) out.push(`<div class="tl tl-split"><span>${esc(slot)}</span><span>${esc(sub)}</span></div>`);
  if (p.weapon) {
    out.push(`<div class="tl tl-split"><span>${esc(ds(p.weapon.damage))}</span><span>${esc(ds(p.weapon.attack_speed))}</span></div>`);
    line(ds(p.weapon.dps));
  }
  line(ds(p.armor));
  for (const st of p.stats || []) line(ds(st), "", rgb(st.display?.color));
  line(ds(p.durability));
  for (const r of Object.values(p.requirements || {})) line(ds(r));
  for (const sp of p.spells || []) line(sp.description, "tl-use");
  if (p.description) line(p.description, p.recipe ? "tl-use" : "tl-flavor");
  return out.join("");
}
function coins(sp) {
  return sp?.value ? `<div class="tl tl-sell">Sell Price: ${money(sp.value)}</div>` : "";
}
const STAT_FULL = { STRENGTH: "Strength", AGILITY: "Agility", STAMINA: "Stamina", INTELLECT: "Intellect", SPIRIT: "Spirit", ATTACK_POWER: "Attack Power",
  RANGED_ATTACK_POWER: "Ranged Attack Power", CRIT_RATING: "Critical Strike", HIT_RATING: "Hit", SPELL_HEALING_DONE: "Spell Healing",
  SPELL_DAMAGE_DONE: "Spell Damage", SPELL_POWER: "Spell Power", MANA_REGENERATION: "Mana Regeneration per 5 sec", DEFENSE_SKILL_RATING: "Defense",
  DODGE_RATING: "Dodge", EXTRA_ARMOR: "Armor", FIRE_RESISTANCE: "Fire Resistance", FROST_RESISTANCE: "Frost Resistance",
  SHADOW_RESISTANCE: "Shadow Resistance", NATURE_RESISTANCE: "Nature Resistance", ARCANE_RESISTANCE: "Arcane Resistance",
  BONUS_STAT_FIRE_DAMAGE_DONE: "Fire Damage", BONUS_STAT_NATURE_DAMAGE_DONE: "Nature Damage", BONUS_STAT_FROST_DAMAGE_DONE: "Frost Damage",
  BONUS_STAT_SHADOW_DAMAGE_DONE: "Shadow Damage" };
function renderItemTip(t) {
  const p = t.preview || {};
  const q = t.preview ? qualityOf(p.quality) : t.quality;
  let html = `<div class="tip-head">${icon({ icon: t.icon, quality: q })}<span class="tip-name q${q}">${esc(t.suffix_name || p.name || t.name)}</span></div>`;
  html += previewLines(p);
  if (t.suffix_stats?.length || t.suffix_other) {
    // In game the suffix stats sit with the base stats; here they follow, marked when not exact.
    html += (t.suffix_stats || []).map((l) => `<div class="tl tl-suffix">+${l.min === l.max ? l.value : `${l.min}–${l.max}`} ${STAT_FULL[l.stat] || l.stat}</div>`).join("");
    if (t.suffix_other) html += `<div class="tl tl-flavor">+ ${t.suffix_other === 1 ? "another suffix stat" : `${t.suffix_other} more suffix stats`} not shown</div>`;
    if (!t.suffix_exact && t.suffix_stats?.length) html += `<div class="tl tl-flavor">Suffix range: this slot isn't checked against real gear yet.</div>`;
  }
  if (p.recipe?.item) {
    const r = p.recipe.item;
    html += `<div class="tip-sep"></div><div class="tl q${qualityOf(r.quality)}">${esc(r.name)}</div>${previewLines(r)}`;
    if (p.recipe.reagents_display_string) html += `<div class="tl">Reagents: ${esc(p.recipe.reagents_display_string)}</div>`;
  }
  html += coins(p.sell_price);
  if (!t.preview) html += `<div class="tl tl-flavor">Details appear after the collector looks this item up.</div>`;
  const hint = hintCopy(t.hint);
  html += `<div class="tip-foot"><div class="tip-foot-title">In the ${esc(factionName(t.house))} auction house</div>
    <div class="row"><span>Buyout</span>${money(t.min)}</div>
    <div class="row"><span>Market value</span>${money(t.fair)}</div>
    <div class="tip-avail">${t.available ? `${count(t.available)} available` : "None listed now"}</div>${
      hint ? `<div class="tip-hint hint-${esc(t.hint.kind)}"><b>${hint.label}</b> · ${esc(hint.short)}</div>` : ""}</div>`;
  return html;
}
const itemTips = new Map(); // key → { at, p }: prices change every scan, so entries expire
const TIP_TTL = 60000;
let tipFor = null, tipShown = null; // requested vs. actually showing
const touchOnly = () => matchMedia("(hover: none)").matches;
async function itemTip(el, ev) {
  const id = el.dataset.tipItem, variant = el.dataset.tipVariant || "";
  tipFor = el;
  const key = `${id}/${variant}/${state.house}`;
  const cached = itemTips.get(key);
  if (!cached || Date.now() - cached.at > TIP_TTL) {
    itemTips.set(key, { at: Date.now(), p: api(`/api/item/${id}/tooltip?house=${encodeURIComponent(state.house)}${variant ? `&variant=${encodeURIComponent(variant)}` : ""}`).catch((err) => { itemTips.delete(key); throw err; }) });
  }
  let t;
  try { t = await itemTips.get(key).p; } catch { return; }
  if (tipFor !== el) return; // the pointer moved on while loading
  const r = el.getBoundingClientRect();
  tip.classList.add("item-tip"); // before showTip, so it is measured at its final width
  showTip(renderItemTip(t), ev?.clientX != null ? ev : { clientX: r.right, clientY: r.top });
  tipShown = el;
}
function endItemTip() { tipFor = tipShown = null; hideTip(); }
// Touch screens fire compat mouseover/focus before the click; only the click counts there.
document.addEventListener("mouseover", (e) => { const el = e.target.closest?.("[data-tip-item]"); if (el && !touchOnly()) itemTip(el, e); });
document.addEventListener("mouseout", (e) => { const el = e.target.closest?.("[data-tip-item]"); if (el && !touchOnly() && !el.contains(e.relatedTarget)) endItemTip(); });
document.addEventListener("focusin", (e) => { const el = e.target.closest?.("[data-tip-item]"); if (el && !touchOnly()) itemTip(el); });
document.addEventListener("focusout", (e) => { if (e.target.closest?.("[data-tip-item]") && !touchOnly()) endItemTip(); });
document.addEventListener("keydown", (e) => { if (e.key === "Escape" && tipFor) endItemTip(); });
// Touch: a tap on an icon toggles its tooltip instead of following the row's link; a tap
// anywhere else closes it.
document.addEventListener("click", (e) => {
  if (!touchOnly()) return;
  const el = e.target.closest?.("[data-tip-item]");
  if (!el) { if (tipShown) endItemTip(); return; }
  e.preventDefault(); e.stopPropagation();
  if (tipShown === el || tipFor === el) endItemTip(); else itemTip(el, e);
}, true);

/* houses + hero */
async function loadHouses() {
  state.houses = await api("/api/houses");
  const tradeable = state.houses.filter((h) => !h.view_only);
  if (!tradeable.some((h) => h.faction === state.house)) state.house = tradeable[0]?.faction || "";
  renderHouses();
}
function currentHouse() { return state.houses.find((h) => h.faction === state.house) || state.houses.find((h) => !h.view_only); }
function renderHouses() {
  $("#houses").innerHTML = state.houses.filter((h) => !h.view_only).map((h) => `
    <button class="house" role="tab" aria-selected="${h.faction === state.house}" data-house="${h.faction}">
      ${crest(h.faction)}<span><strong>${factionName(h.faction)}</strong><small>${count(h.listings)} listings</small></span>
    </button>`).join("");
  const h = currentHouse();
  const latest = Math.max(0, ...state.houses.map((x) => x.last_scan));
  const fresh = latest && Date.now() / 1000 - latest < 75 * 60;
  $("#scan").innerHTML = `<span class="dot ${latest ? (fresh ? "" : "warn") : "bad"}"></span>Last scan ${ago(latest)}`;
  $("#hero-kicker").textContent = `WoW Forever · EU · PvP${h ? ` · ${factionName(h.faction)}` : ""}`;
  $("#hero-stats").innerHTML = h ? `
    <div><dt>Listings</dt><dd>${count(h.listings)}</dd></div>
    <div><dt>Items</dt><dd>${count(h.items)}</dd></div>
    <div><dt>Last scan</dt><dd><span class="dot ${fresh ? "" : "warn"}"></span>${ago(h.last_scan)}</dd></div>` : "";
}
// A link that belongs to one house (the Tracker's and Professions', priced at Horde) selects it before the hash changes,
// so the item page opens on the prices the link was shown with.
document.addEventListener("click", (e) => {
  const a = e.target.closest?.("a[data-house-link]");
  const f = a?.dataset.houseLink;
  if (!f || f === state.house || !state.houses.some((h) => h.faction === f && !h.view_only)) return;
  state.house = f; store.set("house", f); renderHouses();
});
$("#houses").addEventListener("click", (e) => {
  const b = e.target.closest("[data-house]");
  if (!b) return;
  state.house = b.dataset.house; store.set("house", state.house);
  renderHouses(); route();
});

/* refine controls */
function renderQuality() {
  $("#quality").innerHTML = QUALITY.map((q, i) =>
    `<button class="chip q${i}" aria-pressed="${state.quality.has(i)}" data-q="${i}">${q}</button>`).join("");
}
$("#quality").addEventListener("click", (e) => {
  const b = e.target.closest("[data-q]");
  if (!b) return;
  const q = +b.dataset.q;
  state.quality.has(q) ? state.quality.delete(q) : state.quality.add(q);
  store.set("quality", [...state.quality]);
  renderQuality(); refreshList();
});
let debounce;
const onFilter = () => { clearTimeout(debounce); debounce = setTimeout(refreshList, 220); };
for (const [id, key] of [["req-min", "reqMin"], ["req-max", "reqMax"], ["il-min", "ilMin"], ["il-max", "ilMax"], ["min-sold", "minSold"]]) {
  $(`#${id}`).addEventListener("input", (e) => { state[key] = e.target.value.trim(); onFilter(); });
}
$("#search").addEventListener("input", (e) => {
  state.q = e.target.value;
  if (!location.hash.startsWith("#/browse")) location.hash = "#/browse";
  onFilter();
});
document.addEventListener("keydown", (e) => {
  if (e.key === "/" && document.activeElement.tagName !== "INPUT") { e.preventDefault(); $("#search").focus(); }
});
$("#browse").addEventListener("click", (e) => {
  const b = e.target.closest("[data-class]");
  if (!b) return;
  state.cls = b.dataset.class;
  if (location.hash !== "#/browse") location.hash = "#/browse";
  refreshList();
});

function listQuery() {
  const p = new URLSearchParams({ house: state.house, sort: state.sort, dir: state.dir, offset: state.offset, limit: 100 });
  if (state.q) p.set("q", state.q);
  if (state.cls) p.set("class", state.cls);
  if (state.quality.size) p.set("quality", [...state.quality].join(","));
  for (const [k, v] of [["req_min", state.reqMin], ["req_max", state.reqMax], ["ilvl_min", state.ilMin], ["ilvl_max", state.ilMax], ["min_sold", state.minSold]]) if (v) p.set(k, v);
  return p;
}

/* list view */
const COLS = [
  { key: "name", label: "Item" },
  { key: "min", label: "Buyout" },
  { key: "fair", label: "Market value", opt: true },
  { key: "available", label: "Available" },
  { key: "sold", label: "Sold / day" },
  { key: "change", label: "24h", opt: true },
];
async function refreshList(append) {
  if (!append) state.offset = 0;
  const view = $("#view");
  if (!view.querySelector(".items")) view.innerHTML = `<div class="panel table-panel"><div class="empty-state">Loading the auction house…</div></div>`;
  let data;
  try { data = await api(`/api/items?${listQuery()}`); }
  catch (err) { view.innerHTML = emptyState("No auction data yet", `${esc(err.message)}. Start the collector and give it one cycle (about a minute).`); return; }
  state.rows = append ? state.rows.concat(data.rows) : data.rows;
  state.total = data.total;
  renderBrowse(data.classes, data.all_count);
  const sorted = { value: "gold on the market", sold: "units sold per day", turnover: "gold traded per day", min: "buyout", fair: "market value", available: "quantity available", change: "24h change", name: "name" }[state.sort];
  view.innerHTML = `
    <div class="panel table-panel">
      <div class="list-head">
        <h2>${esc(state.cls || "All items")}</h2>
        <p>${count(state.total)} items · sorted by ${sorted}</p>
        <span class="pill">${crest(state.house).replace('class="crest"', 'class="crest" style="width:18px;height:18px"')}${factionName(state.house)} · PvP · EU</span>
      </div>
      ${data.unnamed > 20 ? `<p class="fine names-note">Still looking up item names and icons: ${count(data.unnamed)} of ${count(data.all_count)} to go. They fill in with each scan (every 30 minutes); until then items show as "Item #id".</p>` : ""}
      ${state.rows.length ? `<div class="scroll-x"><table class="items">
        <thead><tr>${COLS.map((c) => `<th class="${c.opt ? "opt" : ""}" ${state.sort === c.key ? `aria-sort="${state.dir === "asc" ? "ascending" : "descending"}"` : ""}><button data-sort="${c.key}">${c.label}</button></th>`).join("")}</tr></thead>
        <tbody>${state.rows.map(rowHTML).join("")}</tbody>
      </table></div>
      ${state.rows.length < state.total ? `<div class="more"><button class="btn" id="more">Show 100 more</button></div>` : ""}`
      : emptyState("Nothing matches", "Loosen the filters or clear the search.")}
    </div>`;
  $("#more")?.addEventListener("click", () => { state.offset += 100; refreshList(true); });
}
function rowHTML(r) {
  const href = `#/item/${r.id}${r.variant ? `?variant=${encodeURIComponent(r.variant)}` : ""}`;
  const sub = [r.ilvl ? `Item level <b>${r.ilvl}</b>` : "", r.req_level > 1 ? `Requires level <b>${r.req_level}</b>` : "", r.variant && !r.suffix ? esc(r.variant) : ""].filter(Boolean).join(" · ");
  return `<tr tabindex="0" data-href="${href}">
    <td><div class="item-cell">${icon(r)}<div><div class="item-name q${r.quality}">${esc(r.name)}</div><div class="item-sub">${sub || esc(r.class)}</div></div></div></td>
    <td>${money(r.min)}</td>
    <td class="opt">${money(r.fair)}</td>
    <td>${count(r.available)}${r.auctions > 1 ? `<span class="sub-num">${count(r.auctions)} auctions</span>` : ""}</td>
    <td>${r.sold_hi ? range(r.sold_est, r.sold_lo, r.sold_hi) : `<span class="none">—</span>`}${r.volatile ? `<span class="vol" title="Price swings a lot (coefficient of variation above 0.5)">volatile</span>` : ""}</td>
    <td class="opt">${change(r.change_24h)}</td>
  </tr>`;
}
$("#view").addEventListener("click", (e) => {
  // Only the browse list's own headers: other pages (Professions) sort with data-sort too, and
  // their clicks bubble up to #view.
  const s = e.target.closest("table.items [data-sort]");
  if (s) {
    const k = s.dataset.sort;
    state.dir = state.sort === k && state.dir === "desc" ? "asc" : "desc";
    if (k === "name" && state.sort !== k) state.dir = "asc";
    state.sort = k; refreshList(); return;
  }
  const tr = e.target.closest("tr[data-href]");
  if (tr) location.hash = tr.dataset.href;
});
$("#view").addEventListener("keydown", (e) => {
  const tr = e.target.closest("tr[data-href]");
  if (tr && e.key === "Enter") location.hash = tr.dataset.href;
});
function renderBrowse(classes, all) {
  if (classes) { state.classes = classes; state.allCount = all; } else { classes = state.classes || []; all = state.allCount || 0; }
  const items = [{ name: "", label: "All items", count: all }, ...classes.map((c) => ({ name: c.name, label: c.name, count: c.count }))];
  $("#browse").innerHTML = items.map((c) =>
    `<li><button data-class="${esc(c.name)}" aria-pressed="${state.cls === c.name}"><span>${esc(c.label)}</span><span class="count">${count(c.count)}</span></button></li>`).join("");
}
// suffixList links every suffix of an item (listed now first); current marks the one shown.
function suffixList(id, variants, current) {
  return `<div class="suffix-list">${variants.map((v) => `
    <a class="suffix ${v.variant === current ? "here" : ""}" href="#/item/${id}?variant=${encodeURIComponent(v.variant)}">
      <span>${esc(v.suffix || v.variant)}</span>
      <span class="right">${v.available ? `${money(v.min)}<small>${count(v.available)} listed</small>` : `<small>not listed now</small>`}</span>
    </a>`).join("")}</div>`;
}
const emptyState = (h, p) => `<div class="empty-state"><h3>${h}</h3><p>${p}</p></div>`;

/* item view */
async function renderItem(id, variant) {
  const view = $("#view");
  view.innerHTML = `<div class="panel"><div class="empty-state">Loading item…</div></div>`;
  const vq = variant ? `&variant=${encodeURIComponent(variant)}` : "";
  let item, hist, sell;
  try {
    [item, hist, sell] = await Promise.all([
      api(`/api/item/${id}?house=${state.house}${vq}`),
      api(`/api/item/${id}/history?house=${state.house}&range=${state.range}${vq}`),
      api(`/api/item/${id}/sell?house=${state.house}&days=14${vq}`).catch((e) => ({ error: e.message })),
    ]);
  } catch (err) {
    view.innerHTML = `<a class="back" href="#/browse">← Back to the auction house</a>` + `<div class="panel">${emptyState("Item not found", esc(err.message))}</div>`;
    return;
  }
  const it = item.item, h = item.house, hint = hintCopy(it.hint);
  if (state.classes) renderBrowse();
  else api(`/api/items?house=${state.house}&limit=1`).then((d) => renderBrowse(d.classes, d.all_count)).catch(() => {});
  const variants = item.variants || [];
  // Random-suffix gear is priced per suffix; the plain item has nothing of its own to show.
  if (!variant && variants.length && !item.houses.some((x) => x.row)) {
    view.innerHTML = `
      <a class="back" href="#/browse">← Back to the auction house</a>
      <section class="item-head qh${it.quality}">
        ${icon(it, true)}
        <div><h2 class="q${it.quality}">${esc(it.name)}</h2><div class="meta">Comes with a random suffix · each one has its own prices and history</div></div>
      </section>
      <section class="panel"><h3 class="panel-title">Pick a suffix <span class="aside">${factionName(h.faction)} auction house</span></h3>${suffixList(id, variants, "")}</section>`;
    return;
  }
  const sub = [`<span class="q${it.quality}">${QUALITY[it.quality] || ""}</span>`, it.ilvl ? `Item level <b>${it.ilvl}</b>` : "",
    it.req_level > 1 ? `Requires level <b>${it.req_level}</b>` : "", it.subclass ? esc(it.subclass) : "", `Item ID <b>${it.id}</b>`].filter(Boolean);
  view.innerHTML = `
    <a class="back" href="#/browse">← Back to the auction house</a>
    <section class="item-head qh${it.quality}">
      ${icon(it, true)}
      <div><h2 class="q${it.quality}">${esc(it.name)}${it.variant && !it.suffix ? ` <small class="item-sub">${esc(it.variant)}</small>` : ""}</h2><div class="meta">${sub.join("<span aria-hidden='true'>◆</span>")}</div></div>
      <div class="best"><small>Lowest buyout · ${factionName(h.faction)}</small>${money(it.min, { zero: "Not listed" })}</div>
    </section>
    ${hint ? `<div class="hint-bar hint-${esc(it.hint.kind)}" role="note"><b>${hint.label}</b><span>${esc(hint.body)}</span></div>` : ""}
    <dl class="stats">
      <div class="stat"><dt>Lowest buyout</dt><dd>${money(it.min, { zero: "Not listed" })}<span class="note">${factionName(h.faction)} auction house</span></dd></div>
      <div class="stat"><dt>Market value</dt><dd>${money(it.fair)}<span class="note">cheapest 20% of units, 7-day median</span></dd></div>
      <div class="stat"><dt>Median</dt><dd>${money(it.median)}<span class="note">of all listed units</span></dd></div>
      <div class="stat"><dt>Available</dt><dd>${count(it.available)}<span class="note">${count(it.auctions)} auctions · scanned ${ago(h.last_scan)}</span></dd></div>
      <div class="stat"><dt>24h change</dt><dd>${change(it.change_24h)}<span class="note">market value</span></dd></div>
      <div class="stat"><dt>Sold per day</dt><dd>${it.sold_hi ? num(it.sold_est) : "—"}<span class="note">${it.sold_hi ? `range ${num(it.sold_lo)}–${num(it.sold_hi)}, this house` : "no sales seen yet"}</span></dd></div>
    </dl>
    <div class="item-grid">
      <div class="stack">
        <section class="panel">
          <h3 class="panel-title">Price history
            <span class="seg" role="group" aria-label="Range">${["24h", "7d", "30d", "all"].map((r) => `<button data-range="${r}" aria-pressed="${state.range === r}">${r === "all" ? "All" : r}</button>`).join("")}</span>
          </h3>
          <div class="chart" id="chart"></div>
          <div class="legend"><span>Market value (p20)</span><span class="l-min">Lowest buyout</span><span class="l-bar">Units listed</span></div>
        </section>
        <section class="panel">
          <h3 class="panel-title">Price distribution <span class="aside">listed now · bought in the last 48 h</span></h3>
          <div class="chart book-plot" id="book"><div class="empty-state">Loading the order book…</div></div>
          <div class="legend"><span class="l-listed">Units listed now</span><span class="l-sold">Units bought, last 48 h</span><span class="l-fair">Market value</span><span class="l-paid">Median paid, 24 h</span></div>
          <p class="fine" id="book-note">Hover a price to see what buying everything up to it costs.</p>
        </section>
        <section class="panel when" id="when"></section>
      </div>
      <div class="stack">
        ${variants.length ? `<section class="panel"><h3 class="panel-title">Suffixes <span class="aside">this house</span></h3>${suffixList(id, variants, variant)}</section>` : ""}
        <section class="panel">
          <h3 class="panel-title">Auction houses <span class="aside">PvP · EU</span></h3>
          ${item.houses.map((x) => `
            <a class="house-card ${x.house.id === h.id ? "here" : ""}" href="#/item/${it.id}${variant ? `?variant=${encodeURIComponent(variant)}` : ""}" data-switch="${x.house.faction}">
              ${crest(x.house.faction)}
              <div><strong>${factionName(x.house.faction)}</strong><small>${x.row ? `${count(x.row.available)} available · market ${plain(x.row.fair)}` : "Not listed"}</small></div>
              <div class="right">${x.row ? money(x.row.min) : `<span class="none">—</span>`}<small style="display:block">${x.house.id === h.id ? "you are here" : x.house.view_only ? "view only" : `${Math.round(x.house.cut * 100)}% cut`}</small></div>
            </a>`).join("")}
        </section>
        <section class="panel">
          <h3 class="panel-title">How it sells <span class="aside">this house, 7 days</span></h3>
          <div class="kv"><div><b>Sold per day</b><small>best estimate, with the floor and ceiling</small></div><div class="val">${it.sold_hi ? range(it.sold_est, it.sold_lo, it.sold_hi) : "—"}</div></div>
          <div class="kv"><div><b>Sale rate</b><small>share of ended listings that sold</small></div><div class="val">${it.sell_through >= 0 ? `<span class="meter"><i style="width:${Math.min(100, it.sell_through * 100)}%"></i></span>${pct(it.sell_through)}` : "—"}</div></div>
          <div class="kv"><div><b>Typical sale price</b><small>median of auctions that sold, 14 days</small></div><div class="val">${money(medianSold(sell))}</div></div>
          <p class="fine">Sales are inferred from listings that vanish between scans, so every figure is a range. Items posted and bought between two scans are never seen.</p>
        </section>
      </div>
    </div>`;
  drawChart(hist.points);
  renderWhen(sell);
  // The page may have moved on (another item or house) by the time the book arrives.
  const bookFor = `${id}|${variant || ""}|${state.house}`;
  $("#book").dataset.for = bookFor;
  const bookHere = () => $("#book")?.dataset.for === bookFor;
  api(`/api/item/${id}/book?house=${state.house}${vq}`).then((b) => { if (bookHere()) drawBook(b, it.fair); })
    .catch((err) => { if (bookHere()) $("#book").innerHTML = emptyState("No order book", esc(err.message)); });
  view.querySelectorAll("[data-range]").forEach((b) => b.addEventListener("click", async () => {
    state.range = b.dataset.range; store.set("range", state.range);
    view.querySelectorAll("[data-range]").forEach((x) => x.setAttribute("aria-pressed", x === b));
    const h2 = await api(`/api/item/${id}/history?house=${state.house}&range=${state.range}${vq}`);
    drawChart(h2.points);
  }));
  view.querySelectorAll("[data-switch]").forEach((a) => a.addEventListener("click", () => {
    state.house = a.dataset.switch; store.set("house", state.house); renderHouses();
    setTimeout(route, 0);
  }));
}
function plain(c) {
  if (!c) return "—";
  const g = Math.floor(c / 10000), sv = Math.floor((c % 10000) / 100), cp = c % 100;
  return g ? `${g.toLocaleString("en-GB")}g${g < 100 && sv ? ` ${sv}s` : ""}` : sv ? `${sv}s${cp ? ` ${cp}c` : ""}` : `${cp}c`;
}
function medianSold(sell) {
  if (!sell || sell.error) return 0;
  const prices = sell.blocks.filter((b) => b.median_sold_price).map((b) => b.median_sold_price).sort((a, b) => a - b);
  return prices.length ? prices[Math.floor(prices.length / 2)] : 0;
}

/* chart */
function drawChart(points) {
  const el = $("#chart");
  if (!el) return;
  const pts = points.filter((p) => p.p20 || p.min || p.listed);
  if (pts.length < 2) { el.innerHTML = emptyState("Not enough history yet", "The chart fills in as the collector takes snapshots every 30 minutes."); return; }
  const W = el.clientWidth, H = el.clientHeight, padL = 54, padR = 12, padT = 10, padB = 26, barH = 56;
  const t0 = pts[0].t, t1 = pts[pts.length - 1].t;
  const prices = pts.flatMap((p) => [p.p20, p.min]).filter(Boolean);
  const lo = Math.min(...prices) * 0.92, hi = Math.max(...prices) * 1.05;
  const maxListed = Math.max(1, ...pts.map((p) => p.listed));
  const x = (t) => padL + ((t - t0) / Math.max(1, t1 - t0)) * (W - padL - padR);
  const y = (v) => padT + (1 - (v - lo) / Math.max(1, hi - lo)) * (H - padT - padB - barH - 8);
  const step = (key) => {
    let d = "", pen = false;
    pts.forEach((p, i) => {
      const v = p[key];
      if (!v) { pen = false; return; }
      d += pen ? ` H${x(p.t).toFixed(1)} V${y(v).toFixed(1)}` : ` M${x(p.t).toFixed(1)} ${y(v).toFixed(1)}`;
      pen = true;
      if (i === pts.length - 1) d += ` H${x(p.t).toFixed(1)}`;
    });
    return d;
  };
  const ticks = 4, grid = [], labels = [];
  for (let i = 0; i <= ticks; i++) {
    const v = lo + ((hi - lo) * i) / ticks;
    grid.push(`<line x1="${padL}" x2="${W - padR}" y1="${y(v)}" y2="${y(v)}"/>`);
    labels.push(`<text x="${padL - 8}" y="${y(v) + 4}" text-anchor="end">${shortGold(v)}</text>`);
  }
  const tlabels = [];
  const nT = Math.min(6, pts.length);
  for (let i = 0; i < nT; i++) {
    const t = t0 + ((t1 - t0) * i) / (nT - 1);
    const d = new Date(t * 1000);
    const lbl = t1 - t0 > 2 * 86400 ? d.toLocaleDateString("en-GB", { day: "numeric", month: "short", timeZone: "Europe/Berlin" }) : d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", timeZone: "Europe/Berlin" });
    tlabels.push(`<text x="${x(t)}" y="${H - 6}" text-anchor="${i === 0 ? "start" : i === nT - 1 ? "end" : "middle"}">${lbl}</text>`);
  }
  // Bar width follows the spacing between snapshots (hourly), capped so a sparse series
  // doesn't turn into slabs; bars are clipped to the plot area.
  let gap = Infinity;
  for (let i = 1; i < pts.length; i++) gap = Math.min(gap, x(pts[i].t) - x(pts[i - 1].t));
  const bw = Math.max(1.5, Math.min(10, (isFinite(gap) ? gap : 10) * 0.7));
  const bars = pts.map((p) => {
    const h = (p.listed / maxListed) * barH;
    return `<rect class="bar" x="${(x(p.t) - bw / 2).toFixed(1)}" y="${(H - padB - h).toFixed(1)}" width="${bw.toFixed(1)}" height="${h.toFixed(1)}" rx="1"/>`;
  }).join("");
  const area = step("p20");
  const fillPath = area ? `${area} V${H - padB - barH - 8} H${x(pts.find((p) => p.p20)?.t ?? t0)} Z` : "";
  el.innerHTML = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="Price history">
    <defs><linearGradient id="fill" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="#d8b25c" stop-opacity=".28"/><stop offset="1" stop-color="#d8b25c" stop-opacity="0"/></linearGradient>
      <clipPath id="plot"><rect x="${padL}" y="0" width="${W - padL - padR}" height="${H}"/></clipPath></defs>
    <g class="grid">${grid.join("")}</g><g class="axis">${labels.join("")}${tlabels.join("")}</g>
    <g clip-path="url(#plot)">${bars}</g>
    <path d="${fillPath}" fill="url(#fill)"/>
    <path class="minline" d="${step("min")}"/><path class="p20" d="${area}"/>
    <line class="cross" id="cross" y1="${padT}" y2="${H - padB}" visibility="hidden"/>
  </svg>`;
  const svg = el.querySelector("svg"), cross = $("#cross");
  svg.addEventListener("mousemove", (e) => {
    const r = svg.getBoundingClientRect();
    const mx = ((e.clientX - r.left) / r.width) * W;
    let best = pts[0];
    for (const p of pts) if (Math.abs(x(p.t) - mx) < Math.abs(x(best.t) - mx)) best = p;
    cross.setAttribute("x1", x(best.t)); cross.setAttribute("x2", x(best.t)); cross.setAttribute("visibility", "visible");
    showTip(`<b>${berlin.format(new Date(best.t * 1000))}</b>
      <div class="row"><span>Market value</span>${money(best.p20)}</div>
      <div class="row"><span>Lowest buyout</span>${money(best.min)}</div>
      <div class="row"><span>Units listed</span>${count(best.listed)}</div>`, e);
  });
  svg.addEventListener("mouseleave", () => { cross.setAttribute("visibility", "hidden"); hideTip(); });
}
/* price distribution: units listed at each price above the axis, units bought below it, on one
   unit scale. Prices are grouped in log steps so a dump at a tenth of the price and the wall
   at market value share one chart. */
function drawBook(b, fair) {
  const el = $("#book");
  if (!el) return;
  const listed = b.listed || [], sold = b.sold || [];
  if (!listed.length && !sold.length) {
    // Price-only houses keep no individual auctions, so there's no book to draw.
    el.innerHTML = b.tracked ? emptyState("Nothing listed", "No open listings and no recent purchases on this house.")
      : emptyState("No order book", "Auctions aren't tracked on this house (price only), so its listings by price aren't known.");
    $("#book-note").textContent = "";
    return;
  }
  // Range: cheapest price seen, up to the dearest sale or the 95th-percentile listed unit
  // (and market value), so a single absurd listing doesn't squash the rest.
  const total = listed.reduce((a, l) => a + l.q, 0);
  let acc = 0, p95 = listed.length ? listed[listed.length - 1].p : 0;
  for (const l of listed) { acc += l.q; if (acc >= total * 0.95) { p95 = l.p; break; } }
  const prices = [...listed.map((l) => l.p), ...sold.map((l) => l.p)];
  const lo = Math.min(...prices);
  const hi = Math.max(lo * 1.2, p95, sold.length ? sold[sold.length - 1].p : 0, fair || 0, b.recent_price || 0) * 1.02;
  const W = el.clientWidth, H = el.clientHeight, padL = 44, padR = 12, padT = 18, padB = 22;
  const nBins = Math.max(12, Math.min(48, Math.floor((W - padL - padR) / 9)));
  const lr = Math.log(hi / lo) || 1;
  const binOf = (p) => Math.min(nBins - 1, Math.max(0, Math.floor((Math.log(p / lo) / lr) * nBins)));
  const bins = Array.from({ length: nBins }, (_, i) => ({ from: lo * Math.exp((lr * i) / nBins), to: lo * Math.exp((lr * (i + 1)) / nBins), q: 0, n: 0, sq: 0, sn: 0 }));
  let above = 0;
  for (const l of listed) { if (l.p > hi) { above += l.q; continue; } const x = bins[binOf(l.p)]; x.q += l.q; x.n += l.n; }
  for (const l of sold) { if (l.p > hi) continue; const x = bins[binOf(l.p)]; x.sq += l.q; x.sn += l.n; }
  const maxQ = Math.max(1, ...bins.map((x) => Math.max(x.q, x.sq)));
  const plotW = W - padL - padR, bw = plotW / nBins;
  const showSold = b.tracked;
  const mid = showSold ? padT + (H - padT - padB) * 0.6 : H - padB;
  const upH = mid - padT, downH = H - padB - mid - 4;
  const xOf = (p) => padL + (Math.log(p / lo) / lr) * plotW;
  const up = (q) => (q / maxQ) * upH, down = (q) => (q / maxQ) * downH;
  const bars = bins.map((x, i) => {
    const x0 = padL + i * bw + 1, w = Math.max(1, bw - 2);
    const u = x.q ? Math.max(2, up(x.q)) : 0, d = x.sq ? Math.max(2, down(x.sq)) : 0;
    return (u ? `<rect class="bk-listed" x="${x0.toFixed(1)}" y="${(mid - u).toFixed(1)}" width="${w.toFixed(1)}" height="${u.toFixed(1)}" rx="2"/>` : "") +
      (showSold && d ? `<rect class="bk-sold" x="${x0.toFixed(1)}" y="${(mid + 4).toFixed(1)}" width="${w.toFixed(1)}" height="${d.toFixed(1)}" rx="2"/>` : "");
  }).join("");
  const ref = (p, cls, label, anchorRight) => p && p >= lo && p <= hi ? `<line class="${cls}" x1="${xOf(p)}" x2="${xOf(p)}" y1="${padT - 4}" y2="${H - padB}"/>
    <text class="bk-ref-lbl" x="${xOf(p) + (anchorRight ? -4 : 4)}" y="${padT + 6}" text-anchor="${anchorRight ? "end" : "start"}">${label} ${shortGold(p)}</text>` : "";
  // Keep the two reference labels apart: the lower price's label points left.
  const paid = b.recent_price, lowerIsFair = fair && paid ? fair < paid : true;
  const ticks = [];
  for (let i = 0; i <= 4; i++) {
    const p = lo * Math.exp((lr * i) / 4);
    ticks.push(`<text x="${padL + (plotW * i) / 4}" y="${H - 6}" text-anchor="${i === 0 ? "start" : i === 4 ? "end" : "middle"}">${shortGold(p)}</text>`);
  }
  const yl = `<text x="${padL - 8}" y="${padT + 4}" text-anchor="end">${count(maxQ)}</text>${showSold ? `<text x="${padL - 8}" y="${H - padB}" text-anchor="end">${count(maxQ)}</text>` : ""}<text x="${padL - 8}" y="${mid + 4}" text-anchor="end">0</text>`;
  el.innerHTML = `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="Units listed and bought by price">
    <g class="axis">${ticks.join("")}${yl}</g>
    <line class="bk-axis" x1="${padL}" x2="${W - padR}" y1="${mid}" y2="${mid}"/>
    ${bars}
    ${ref(fair, "bk-fair", "market", lowerIsFair)}${ref(paid, "bk-paid", "paid", !lowerIsFair)}
    <rect class="bk-hover" id="bk-hover" y="${padT - 4}" height="${H - padB - padT + 4}" width="${bw}" visibility="hidden"/>
  </svg>`;
  $("#book-note").textContent = `${above ? `${count(above)} more listed above ${shortGold(hi)}, off the chart. ` : ""}${
    showSold ? "Purchases are what the scans can see: gear counts only if no cheaper copy outlasted it." : "Sales aren't tracked on this house (price only)."} Hover a price to see what buying everything up to it costs.`;
  const svg = el.querySelector("svg"), hov = $("#bk-hover");
  const pick = (e) => {
    const r = svg.getBoundingClientRect();
    const mx = ((e.clientX - r.left) / r.width) * W;
    const i = Math.floor((mx - padL) / bw);
    if (i < 0 || i >= nBins) { hov.setAttribute("visibility", "hidden"); hideTip(); return; }
    const x = bins[i];
    // Buying every listing up to the end of this step, cheapest first.
    let units = 0, cost = 0, next = 0;
    for (const l of listed) {
      if (l.p < x.to) { units += l.q; cost += l.q * l.p; } else { next = l.p; break; }
    }
    hov.setAttribute("x", padL + i * bw); hov.setAttribute("visibility", "visible");
    showTip(`<b>${plain(Math.round(x.from))} – ${plain(Math.round(x.to))}</b>
      <div class="row"><span>Listed here</span>${count(x.q)} in ${count(x.n)} auction${x.n === 1 ? "" : "s"}</div>
      ${showSold ? `<div class="row"><span>Bought, 48 h</span>${count(x.sq)} in ${count(x.sn)} sale${x.sn === 1 ? "" : "s"}</div>` : ""}
      <div class="row"><span>Buy all up to here</span>${count(units)} for ${plain(cost)}</div>
      <div class="row"><span>Next listing then</span>${next ? plain(next) : "none"}</div>`, e);
  };
  svg.addEventListener("mousemove", pick);
  svg.addEventListener("mouseleave", () => { hov.setAttribute("visibility", "hidden"); hideTip(); });
}
function shortGold(c) {
  const g = c / 10000;
  if (g >= 1000) return `${(g / 1000).toFixed(1)}k g`;
  if (g >= 1) return `${g >= 100 ? g.toFixed(0) : g.toFixed(1)}g`;
  return c >= 100 ? `${(c / 100).toFixed(0)}s` : `${Math.round(c)}c`;
}

/* when to post */
function renderWhen(a) {
  const el = $("#when");
  if (!a || a.error) {
    el.innerHTML = `<h3 class="panel-title">When to post</h3>${emptyState("No selling history yet", esc(a?.error || "Come back after the collector has run for a few days."))}`;
    return;
  }
  const cols = a.blocks.length;
  const cells = a.heat.flat();
  const metric = (c) => c.ranked ? c.expected_net : null;
  const vals = cells.map(metric).filter((v) => v != null);
  const useRate = vals.length < 3;
  const val = (c) => useRate ? (c.sell_rate >= 0 ? c.sell_rate : null) : metric(c);
  const all = cells.map(val).filter((v) => v != null);
  const vmin = Math.min(...all), vmax = Math.max(...all);
  const nowD = (new Date(new Date().toLocaleString("en-US", { timeZone: "Europe/Berlin" })).getDay() + 6) % 7;
  const nowB = Math.floor(new Date(new Date().toLocaleString("en-US", { timeZone: "Europe/Berlin" })).getHours() / a.block_hours);
  let bestD = -1, bestB = -1, bestV = -Infinity;
  a.heat.forEach((row, d) => row.forEach((c, b) => { const v = val(c); if (v != null && v > bestV) { bestV = v; bestD = d; bestB = b; } }));
  const color = (v) => {
    if (v == null) return "";
    const t = vmax > vmin ? (v - vmin) / (vmax - vmin) : 0.6;
    const stops = [[42, 33, 23], [107, 81, 36], [216, 178, 92], [255, 241, 196]];
    const s = t * (stops.length - 1), i = Math.min(stops.length - 2, Math.floor(s)), f = s - i;
    const c = stops[i].map((x, k) => Math.round(x + (stops[i + 1][k] - x) * f));
    return `background:rgb(${c.join(",")})`;
  };
  const days = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
  const grid = [`<div></div>`, ...a.blocks.map((b) => `<div class="hh">${b.label.slice(0, 2)}h</div>`)];
  a.heat.forEach((row, d) => {
    grid.push(`<div class="hl">${days[d]}</div>`);
    row.forEach((c, b) => {
      const v = val(c);
      const cls = ["cell", v == null ? "empty" : "", d === nowD && b === nowB ? "now" : "", d === bestD && b === bestB ? "best" : ""].join(" ");
      grid.push(`<div class="${cls}" style="${color(v)}" data-d="${d}" data-b="${b}" tabindex="${v == null ? -1 : 0}" aria-label="${days[d]} ${c.label}"></div>`);
    });
  });
  const bestBlock = a.blocks.find((b) => b.label === a.best);
  el.innerHTML = `
    <h3 class="panel-title">When to post <span class="aside">last ${a.days} days · Berlin time · ${count(a.ended_units)} units ended</span></h3>
    <div class="verdict">${a.verdict.map((l) => `<p>${esc(l)}</p>`).join("")}</div>
    <div class="heat" style="--cols:${cols}">${grid.join("")}</div>
    <div class="heat-legend"><span>${useRate ? "Sell rate" : "Expected net per listing"}</span><span class="ramp"></span><span>low → high</span>
      <span>· outlined white: now · glowing: best so far · hatched: no data yet</span></div>
    <h3 class="panel-title" style="margin-top:22px">By time of day</h3>
    <div class="scroll-x"><table class="mini">
      <thead><tr><th>Posted</th><th>Typical lowest</th><th>Listed</th><th>Sell rate</th><th>Sold price</th><th>Time to sell</th><th>Undercut ≤2h</th><th>Expected net</th></tr></thead>
      <tbody>${a.blocks.map((b) => `<tr class="${b.label === a.best ? "best-row" : ""}"><td>${b.label}</td><td>${money(b.median_min)}</td><td>${b.median_min || b.median_listed ? count(b.median_listed) : "—"}</td>
        <td>${b.sell_rate >= 0 ? `${pct(b.sell_rate)} <span class="sub-num">${pct(b.sell_lo)}–${pct(b.sell_hi)}</span>` : "—"}</td>
        <td>${money(b.median_sold_price)}</td><td>${dur(b.median_sell_secs)}</td><td>${pct(b.undercut_2h)}</td><td>${b.ranked ? money(b.expected_net) : "—"}</td></tr>`).join("")}</tbody>
    </table></div>
    ${a.positions?.length ? `<h3 class="panel-title" style="margin-top:22px">How hard to undercut</h3>
    <table class="mini"><thead><tr><th>Price when posted</th><th>Posted</th><th>Sell rate</th></tr></thead>
      <tbody>${a.positions.map((p) => `<tr><td>${esc(p.label)}</td><td>${count(p.posted)}</td><td>${p.rate >= 0 ? `${pct(p.rate)} <span class="sub-num">${pct(p.lo)}–${pct(p.hi)}</span>` : "—"}</td></tr>`).join("")}</tbody></table>` : ""}
    ${bestBlock ? "" : `<p class="fine">Rankings appear once each time block has a few finished auctions; expect that after one to two weeks of collection.</p>`}`;
  const heat = el.querySelector(".heat");
  const cellTip = (e) => {
    const t = e.target.closest(".cell");
    if (!t) return hideTip();
    const c = a.heat[t.dataset.d][t.dataset.b];
    showTip(`<b>${days[t.dataset.d]} ${c.label.split(" ").pop()}</b>
      <div class="row"><span>Posted here</span>${count(c.posted)}</div>
      <div class="row"><span>Sell rate</span>${c.sell_rate >= 0 ? `${pct(c.sell_rate)} (${pct(c.sell_lo)}–${pct(c.sell_hi)})` : "—"}</div>
      <div class="row"><span>Typical lowest</span>${money(c.median_min)}</div>
      <div class="row"><span>Sold price</span>${money(c.median_sold_price)}</div>
      <div class="row"><span>Expected net</span>${c.ranked ? money(c.expected_net) : "—"}</div>`, e);
  };
  heat.addEventListener("mousemove", cellTip);
  heat.addEventListener("mouseleave", hideTip);
}
const dur = (s) => !s ? "—" : s >= 3600 ? `${(s / 3600).toFixed(1)} h` : `${Math.round(s / 60)} min`;

/* status */
async function renderStatus() {
  const view = $("#view");
  const s = await api("/api/status").catch((e) => ({ error: e.message }));
  if (s.error) { view.innerHTML = `<div class="panel">${emptyState("No collector status yet", esc(s.error))}</div>`; return; }
  // Feed keys are "faction/houseId/kind"; show them as "Horde · Commodities".
  const feedName = (k) => {
    const [faction, , kind] = k.split("/");
    return `${factionName(faction)} · ${kind === "commodity" ? "Commodities" : "Gear"}`;
  };
  const resultText = { applied: "New data", identical: "Republished, no changes", not_modified: "No change since last scan", error: "Failed" };
  // The status file keeps a feed's last error after it recovers: only a feed failing now is red.
  const feedError = (f) => {
    if (!f.last_error) return "";
    if (f.consecutive_failures) return `<p class="fine error">${esc(f.last_error)}</p>`;
    const when = f.last_error_at ? ` ${ago(Date.parse(f.last_error_at) / 1000)}` : "";
    return `<p class="fine">Recovered. Last error${when}: ${esc(f.last_error)}</p>`;
  };
  const feeds = Object.entries(s.feeds || {}).sort(([a], [b]) => feedName(a).localeCompare(feedName(b)));
  view.innerHTML = `
    <section class="panel">
      <h2 class="panel-title">Collector <span class="aside">updated ${ago(Date.parse(s.updated_at) / 1000)}</span></h2>
      <div class="kv"><div><b>Cycles</b><small>successful / total</small></div><div class="val">${count(s.cycles - s.failed_cycles)} / ${count(s.cycles)}</div></div>
      <div class="kv"><div><b>Failed in a row</b><small>alerts after 3</small></div><div class="val ${s.consecutive_failed_cycles ? "error" : ""}">${s.consecutive_failed_cycles}</div></div>
      <div class="kv"><div><b>Version</b><small>build running the collector</small></div><div class="val">${esc(s.version || "unknown")}</div></div>
      <div class="kv"><div><b>Nightly rollup and backup</b></div><div class="val">${s.last_maintenance ? ago(Date.parse(s.last_maintenance) / 1000) : "not yet"}</div></div>
      ${s.last_error && s.consecutive_failed_cycles ? `<p class="fine error">Last error: ${esc(s.last_error)}</p>` : ""}
    </section>
    <div class="status-grid" style="margin-top:16px">${feeds.map(([k, f]) => `
      <section class="panel">
        <h3 class="panel-title">${esc(feedName(k))}</h3>
        <div class="kv"><div><b>Last success</b></div><div class="val">${ago(Date.parse(f.last_success) / 1000)}</div></div>
        <div class="kv"><div><b>Last result</b><small>${count(f.applied_count)} with new data · ${count(f.not_modified_count)} unchanged</small></div><div class="val">${esc(resultText[f.last_result] || f.last_result)}</div></div>
        <div class="kv"><div><b>Auctions</b></div><div class="val">${count(f.n_auctions)}</div></div>
        ${f.publish_lag_seconds ? `<div class="kv"><div><b>Fetched after publish</b><small>how long after Blizzard published the last update</small></div><div class="val">${f.publish_lag_seconds < 120 ? `${f.publish_lag_seconds} s` : `${Math.round(f.publish_lag_seconds / 60)} min`}</div></div>` : ""}
        ${feedError(f)}
      </section>`).join("")}</div>`;
}

/* flips: small trades for the gold you have and how often you trade */
const KIND = {
  relist: ["Relist", "Buy listings dumped under the next price and relist just under it, in the same house."],
  cross: ["Cross", "Buy on one house, sell on the other."],
  alliance: ["Alliance", "Buy on Horde, sell on Blackwater: at what Blackwater buyers lately paid when on record, else for less than Alliance players pay at home."],
};
// Slider positions map to gold on a log scale: 5g … 2000g.
const GOLD_MIN = 5, GOLD_MAX = 2000;
const toGold = (pos) => Math.round(GOLD_MIN * Math.pow(GOLD_MAX / GOLD_MIN, pos / 1000));
const toPos = (gold) => Math.round(1000 * Math.log(gold / GOLD_MIN) / Math.log(GOLD_MAX / GOLD_MIN));
// Mirrors styleProfiles in internal/report/flips.go.
const STYLE = {
  active: { label: "Active", share: 0.5, note: "About hourly · hold, check in, camp" },
  casual: { label: "Casual", share: 0.4, note: "4–5 times a day · hold, check in" },
  away: { label: "Away", share: 0.3, note: "Once or twice a day · hold" },
};
// Older names, kept in the browser, map to the nearest style.
const OLD_STYLE = { high: "active", medium: "casual", low: "away", regular: "casual" };
// Mirrors playProfiles: what to do with the listing once it's up.
const PLAY = {
  hold: ["Hold", "Leave it up, even when undercut."],
  check_in: ["Check in", "Look every few hours; relist when more than this many sell before yours."],
  camp: ["Camp", "Check hourly; relist whenever something sells before yours."],
};
const houseTag = (h) => `<span class="house-tag house-${esc(h)}">${h === "blackwater" ? "Neutral" : esc(h)}</span>`;
// Mirrors Flip.Match: on the commodity AH the newest listing at a price sells first.
const relistTip = (f) => f.play === "hold" ? "" : f.match_cheapest ? " Relist at the cheapest price, not under it: the newest listing at a price sells first." : " Relist just under the cheapest.";
const cancelIf = (f) => f.play === "hold" ? "—" : f.play === "check_in" && f.relist_queue ? count(f.relist_queue) : "undercut";

function renderFlips() {
  const gold = Math.min(GOLD_MAX, Math.max(GOLD_MIN, store.get("gold", 40)));
  let style = store.get("style", "") || OLD_STYLE[store.get("risk", "")] || "casual";
  style = OLD_STYLE[style] || style;
  if (!Object.hasOwn(STYLE, style)) style = "casual";
  $("#view").innerHTML = `
    <section class="panel flips-panel">
      <div class="flips-head">
        <div>
          <h2 class="panel-title">Flips</h2>
          <p class="flips-lede">Trades for your gold and how often you play. Updates after every scan.</p>
        </div>
        <div class="gold-control">
          <label for="gold-num">Your gold</label>
          <div class="gold-row">
            <input type="range" id="gold-range" min="0" max="1000" value="${toPos(gold)}" aria-label="Your gold">
            <span class="gold-input"><input id="gold-num" inputmode="decimal" value="${gold}"><span>g</span></span>
          </div>
          <small id="gold-note"></small>
        </div>
        <div class="gold-control">
          <label for="profit-num">Minimum profit</label>
          <div class="gold-row">
            <span class="gold-input"><input id="profit-num" inputmode="decimal" placeholder="1" value="${minProfitGold()}"><span>g</span></span>
          </div>
          <small id="profit-note">Per flip. At most 500 units a plan.</small>
        </div>
        <div class="risk-control" role="radiogroup" aria-label="How you trade">
          <span class="risk-label">How you trade</span>
          <div class="risk-seg">${Object.entries(STYLE).map(([k, r]) => `<button type="button" role="radio" data-style="${k}" aria-checked="${k === style}">${r.label}</button>`).join("")}</div>
          <small id="risk-note"></small>
        </div>
      </div>
      <div id="flips-out" aria-live="polite"><div class="empty-state">Finding flips…</div></div>
      <details class="rules">
        <summary>How flips are chosen</summary>
        <ul class="reasons">
          <li><b>Plays.</b> Hold: post 24h and leave it, even when undercut; commodities sell the cheaper listings first, then yours. Trade goods are listed at the cheapest price, not under it, since the newest listing at a price sells first; everything else goes 1c under. Check in (casual, active): look every ~5h and relist under the cheapest when more units are listed cheaper than yours than the <b>Cancel if position</b> number, which is what buyers take before your listing runs out. Camp (active): check hourly and relist whenever undercut.</li>
          <li>Each item is planned with every play your style allows and the most profitable one is shown, so active sees everything casual does, and casual everything away does.</li>
          <li><b>Priced from what buyers pay.</b> The resale is capped at the median price paid over the last 24 hours, and needs at least 2 purchases at or above it in the last 12 hours. What you buy, plus everything listed within 10% of your price, must sell within a day (12 hours for camping).</li>
          <li><b>Sliding or swinging prices</b> (asking price down over 10% a day, or a resale more than 15% under market value) are left to camping.</li>
          <li><b>Profit</b> is expected profit: weighed by how often this item's cheapest listings sold, and were undercut, within one round of the play. A relist costs the deposit and about 3%; stock left unsold is valued at what buyers pay then. Hover it for the chance it all sells.</li>
          <li>Ranked by profit. One flip uses at most 50%, 40% or 30% of your gold (active, casual, away) and needs a 20%, 20% or 25% return after the cut (5% Horde, 15% Neutral). Away sells on Horde only.</li>
          <li>Neutral resale is never above the dearer of the Horde and Alliance prices. Horde → Neutral flips sell to Alliance players, only for items they buy often.</li>
          <li><b>Going fast:</b> about half of underpriced listings are gone within an hour of a scan. Buy soon after a scan or skip it.</li>
          <li>Gear only counts as sold if no cheaper copy outlasted it (it may have been cancelled). Anything listed and bought within the hour is never seen.</li>
        </ul>
      </details>
    </section>`;
  const range = $("#gold-range"), num = $("#gold-num");
  let timer, cur = gold;
  const refresh = () => {
    const r = STYLE[style], most = cur * r.share;
    $("#gold-note").textContent = `One flip uses at most ${most >= 1 ? Math.floor(most) + "g" : Math.round(r.share * 100) + "%"}.`;
    $("#risk-note").textContent = r.note;
    document.querySelectorAll("[data-style]").forEach((b) => b.setAttribute("aria-checked", String(b.dataset.style === style)));
    clearTimeout(timer);
    timer = setTimeout(() => loadFlips(cur, style), 120);
  };
  const set = (g, from) => {
    g = Math.min(GOLD_MAX, Math.max(GOLD_MIN, Math.round(g)));
    if (from !== "num") num.value = g;
    if (from !== "range") range.value = toPos(g);
    store.set("gold", g);
    cur = g;
    refresh();
  };
  range.addEventListener("input", () => set(toGold(+range.value), "range"));
  num.addEventListener("input", () => { const v = parseFloat(num.value); if (v > 0) set(v, "num"); });
  $("#profit-num").addEventListener("input", (e) => {
    const v = e.target.value.trim() === "" ? 1 : parseFloat(e.target.value);
    if (!(v >= 0)) return; // half-typed: keep the last value
    store.set("minProfit", v);
    refresh();
  });
  document.querySelectorAll("[data-style]").forEach((b) => b.addEventListener("click", () => {
    style = b.dataset.style;
    store.set("style", style);
    refresh();
  }));
  set(gold);
}

// Live updates: the page polls a cheap version endpoint and reloads the flips after each scan,
// marking flips that weren't there before and showing a toast (for a second monitor).
// gold/style are what the table shows; want is what the controls last asked for, which the
// poll uses so a background refresh never reverts a change that is still loading.
const live = { gold: 0, style: "", want: null, computed: 0, keys: null, newCount: 0, timer: 0, tick: 0 };
const flipKey = (f) => `${f.item_id}:${f.variant || ""}:${f.buy_house}>${f.sell_house}`;

function startLive() {
  stopLive();
  live.timer = setInterval(async () => {
    try {
      const v = await api("/api/flips/version");
      if (v.computed_at > live.computed && live.computed) loadFlips(live.want.gold, live.want.style, true);
    } catch { /* collector briefly unreachable: try again next tick */ }
  }, 20000);
  live.tick = setInterval(updateAge, 30000);
}
function stopLive() {
  clearInterval(live.timer); clearInterval(live.tick);
  live.timer = live.tick = 0;
  clearNewCount();
}
function clearNewCount() {
  live.newCount = 0;
  document.title = document.title.replace(/^\(\d+\) /, "");
}
["pointerdown", "keydown"].forEach((e) => window.addEventListener(e, clearNewCount));

function updateAge() {
  const el = $("#scan-age");
  if (el && live.computed) el.textContent = ago(live.computed);
}

function toast(html) {
  let el = $("#toast");
  if (!el) {
    el = document.createElement("div");
    el.id = "toast"; el.className = "toast"; el.setAttribute("role", "status");
    document.body.append(el);
    el.addEventListener("click", () => el.classList.remove("show"));
  }
  el.innerHTML = html;
  el.classList.add("show");
  clearTimeout(el._t);
  el._t = setTimeout(() => el.classList.remove("show"), 12000);
}

// The least a flip must make, in gold: 1g unless set on the page (the server never goes under 10s).
const minProfitGold = () => { const v = +store.get("minProfit", 1); return v >= 0 ? v : 1; };

let flipsSeq = 0;
async function loadFlips(gold, style, fromScan = false) {
  const seq = ++flipsSeq;
  if (!fromScan) live.want = { gold, style };
  let r;
  try { r = await api(`/api/flips?gold=${gold}&style=${style}&limit=30&min_profit=${minProfitGold()}`); }
  catch (err) {
    const out = $("#flips-out");
    if (out && seq === flipsSeq) out.innerHTML = emptyState("No flips yet", esc(err.message));
    return;
  }
  // A slower response for an earlier gold amount or style must not overwrite a newer one.
  const out = $("#flips-out");
  if (!out || seq !== flipsSeq) return;
  // New flips: only meaningful when the scan changed, not when gold or style did.
  const keys = new Set(r.flips.map(flipKey));
  const sameView = live.gold === gold && live.style === style;
  const prevKeys = live.keys; // live.keys is replaced below, before the rows are drawn
  const isNew = (f) => fromScan && sameView && prevKeys && !prevKeys.has(flipKey(f));
  const fresh = r.flips.filter(isNew).length;
  if (fromScan && sameView && r.computed_at > live.computed) {
    const at = new Date(r.computed_at * 1000).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
    toast(`<b>New scan at ${at}</b><span>${fresh ? `${fresh} new flip${fresh > 1 ? "s" : ""}` : "No new flips"} · ${r.flips.length} in total</span>`);
    if (fresh) {
      live.newCount += fresh;
      document.title = `(${live.newCount}) ${document.title.replace(/^\(\d+\) /, "")}`;
    }
  }
  Object.assign(live, { gold, style, computed: r.computed_at, keys });
  if (!live.timer) startLive();
  const updated = `<p class="fine">Listings as of the scan <span id="scan-age">${ago(r.computed_at)}</span>; this page updates itself after each scan. About half of underpriced listings are gone within an hour of a scan.${
    r.confidence === "good" ? "" : r.confidence === "early" ? " Early estimate: under 3 days of sales history." : " Fair estimate: under 10 days of history."}${
    r.alliance === "tracked" ? "" : " Alliance sales aren't tracked (price_only in config), so Horde → Blackwater flips go only on Blackwater's own buyers."}</p>`;
  if (!r.flips.length) {
    out.innerHTML = emptyState(`Nothing qualifies with ${gold}g for ${STYLE[style].label.toLowerCase()} trading right now`, "That's a normal answer: nothing cheap enough sells fast enough, at a price buyers are paying. Checking more often (active) adds camping, for busier, faster-moving markets. Here's what ruled things out:") + funnelTable(r.funnel) + updated;
    return;
  }
  out.innerHTML = `<div class="scroll-x"><table class="mini flips">
    <thead><tr><th>Item</th><th>Buy from</th><th>Sell at</th><th>Buy at</th><th>List at</th><th>Profit</th><th>Play</th><th title="Units that sell before yours: cheaper, or for trade goods listed later at your price">Cancel if position &gt;</th></tr></thead>
    <tbody>${r.flips.map((f) => `<tr class="${isNew(f) ? "is-new" : ""}">
      <td><div class="item-cell">${icon({ id: f.item_id, name: f.name, icon: f.icon, quality: f.quality })}<div>
        <a class="adv-item q${f.quality ?? 1}" href="#/item/${f.item_id}${f.variant ? `?variant=${encodeURIComponent(f.variant)}` : ""}" title="${esc(f.why)}">${esc(f.name)}</a>${
        isNew(f) || f.gone_soon >= 0.5 ? `<div class="flip-tags">${isNew(f) ? `<span class="tag tag-new">New</span>` : ""}${
        f.gone_soon >= 0.5 ? `<span class="tag tag-hot" title="About ${pct(f.gone_soon)} of listings like this are gone within an hour of a scan">Going fast</span>` : ""}</div>` : ""}</div></div></td>
      <td data-label="Buy from">${houseTag(f.buy_house)}</td>
      <td data-label="Sell at">${houseTag(f.sell_house)}</td>
      <td data-label="Buy at">${count(f.buy_units)} × ≤ ${money(f.buy_up_to_price)}</td>
      <td data-label="List at"${f.recent_price && f.sell_at > f.recent_price ? ` title="Buyers paid a median of ${plain(f.recent_price)} over the last 24 hours"` : ""}>${money(f.sell_at)} <span class="dur">${f.list_hours}h</span></td>
      <td data-label="Profit" class="pos" title="${pct(f.sold_out_chance)} chance it all sells · ${plain(f.profit_if_sold)} if it does">${money(f.expected_profit)}</td>
      <td data-label="Play"><span class="play-name play-${esc(f.play)}" title="${esc((PLAY[f.play]?.[1] || "") + relistTip(f))}">${PLAY[f.play]?.[0] || esc(f.play)}</span></td>
      <td data-label="Cancel if position >" class="num">${cancelIf(f)}</td></tr>`).join("")}</tbody>
  </table></div>${updated}`;
}

function funnelTable(funnel) {
  const routes = Object.entries(funnel || {}).filter(([, f]) => f.candidates > 0).sort();
  if (!routes.length) return "";
  return `<div class="scroll-x"><table class="mini funnel">
    <thead><tr><th>Route</th><th>Items checked</th><th>Sells too slowly</th><th>Nobody paid it lately</th><th>Price falling</th><th>Deposit too high</th><th>No price gap</th><th>Too small</th><th>Needs more gold</th><th>Not listed to buy</th></tr></thead>
    <tbody>${routes.map(([route, f]) => `<tr><td>${esc(route.replace(/(^|→ )(\w)/g, (m) => m.toUpperCase()))}</td><td>${count(f.candidates)}</td>
      <td>${count(f.sells_too_slowly)}</td><td>${count(f.unproven || 0)}</td><td>${count(f.price_falling || 0)}</td><td>${count(f.deposit_too_high || 0)}</td><td>${count(f.no_profitable_gap)}</td><td>${count(f.too_small || 0)}</td><td>${count(f.needs_more_gold)}</td><td>${count(f.not_listed_to_buy)}</td></tr>`).join("")}</tbody>
  </table></div>`;
}

// Links to an item's page on Horde, whatever house is selected (see data-house-link).
function hordeLink(id, name, cls = "") {
  if (!id) return cls ? `<span class="${cls}">${esc(name)}</span>` : esc(name);
  return `<a class="item-link ${cls}" href="#/item/${id}" data-house-link="horde">${esc(name)}</a>`;
}
function hordeItem(items, id, extra = "") {
  const it = items[id] || { name: `Item #${id}`, quality: 1 };
  return `<div class="item-cell">${icon({ id, ...it })}<div>${hordeLink(id, it.name, `item-name q${it.quality}`)}${extra}</div></div>`;
}
/* upgrades: an armory-style paper doll with the best upgrade under each slot */
const DOLL_LEFT = ["HEAD", "NECK", "SHOULDER", "BACK", "CHEST", "SHIRT", "TABARD", "WRIST"];
const DOLL_RIGHT = ["HANDS", "WAIST", "LEGS", "FEET", "FINGER_1", "FINGER_2", "TRINKET_1", "TRINKET_2"];
const DOLL_BOTTOM = ["MAIN_HAND", "OFF_HAND", "RANGED"];
const DOLL_NAME = { HEAD: "Head", NECK: "Neck", SHOULDER: "Shoulder", BACK: "Back", CHEST: "Chest", SHIRT: "Shirt", TABARD: "Tabard",
  WRIST: "Wrist", HANDS: "Hands", WAIST: "Waist", LEGS: "Legs", FEET: "Feet", FINGER_1: "Ring", FINGER_2: "Ring", TRINKET_1: "Trinket",
  TRINKET_2: "Trinket", MAIN_HAND: "Main hand", OFF_HAND: "Off hand", RANGED: "Relic / ranged" };
// upgrade rows use grouped slots; map a doll slot to its group
const dollGroup = (k) => k.startsWith("FINGER") ? "FINGER" : k.startsWith("TRINKET") ? "TRINKET" : k === "HANDS" ? "HAND" : k;
const WEIGHT_ORDER = ["DPS", "HITS", "SPELL_HEALING_DONE", "SPELL_POWER", "SPELL_DAMAGE_DONE", "MANA_REGENERATION", "STRENGTH", "AGILITY", "ATTACK_POWER", "CRIT_RATING", "HIT_RATING", "STAMINA", "INTELLECT", "SPIRIT",
  "ARMOR", "EXTRA_ARMOR", "BLOCK_VALUE", "DEFENSE_SKILL_RATING", "DODGE_RATING", "PARRY_RATING", "BLOCK_RATING"];
const STAT_SHORT = { DPS: "DPS", HITS: "Hits/s", STRENGTH: "Str", AGILITY: "Agi", STAMINA: "Sta", INTELLECT: "Int", SPIRIT: "Spi", ATTACK_POWER: "AP", CRIT_RATING: "Crit", HIT_RATING: "Hit",
  SPELL_HEALING_DONE: "Heal", SPELL_DAMAGE_DONE: "Spell dmg", SPELL_POWER: "SP", MANA_REGENERATION: "MP5", HEALTH_REGEN: "HP5",
  ARMOR: "Armor", BLOCK_VALUE: "Block value", DEFENSE_SKILL_RATING: "Defense", DODGE_RATING: "Dodge", PARRY_RATING: "Parry", BLOCK_RATING: "Block", EXTRA_ARMOR: "Bonus armor" };
// Weights show 2 decimals, small ones (armor) 3.
const weightText = (v) => String(+(+v).toFixed(Math.abs(v) < 0.1 ? 3 : 2));
let upSpecs = null; // [{key, name, icon}] from /api/upgrades/specs
// Edited weights per spec.
// Restoration's key moved when its model changed (2026-12-10): weights edited under the old model
// would override the new one's.
const weightsKey = (p) => (p === "resto" ? "upWeights:resto:2" : `upWeights:${p}`);
const CONTENT = { dungeon: "Dungeon", questing: "Questing", boss: "Boss" };
function statLine(it) {
  const parts = Object.entries(it.stats || {}).filter(([, v]) => v).map(([k, v]) => `+${v} ${STAT_SHORT[k] || k.toLowerCase().replace(/_/g, " ")}`);
  if (it.block) parts.unshift(`${it.block} block`);
  if (it.armor) parts.unshift(`${it.armor} armor`);
  if (it.dps) parts.unshift(`${it.dps.toFixed(1)} dps${it.speed ? ` · ${it.speed.toFixed(2)} speed` : ""}`);
  const line = parts.join(" · ");
  return it.approx && line ? `<span class="approx" title="Suffix stats worked out from the game data; this slot isn't checked against a real character yet, so they may be off by a point or two.">≈ ${line}</span>` : line;
}
function signed(v) { return !v ? `<span class="none">—</span>` : `<span class="${v > 0 ? "up" : "down"}">${v > 0 ? "+" : ""}${Math.round(v)}</span>`; }
const itemHref = (it) => `#/item/${it.id}${it.variant ? `?variant=${encodeURIComponent(it.variant)}` : ""}`;
function dollIcon(it) {
  const q = it ? it.quality ?? 1 : -1;
  return `<span class="doll-icon q-border${q}">${it && it.icon ? `<img src="${esc(it.icon)}" alt="" loading="lazy">` : ""}</span>`;
}
// For a ring/trinket the upgrade belongs to the one it replaces (or the empty one).
function upgradesFor(key, doll, rows) {
  const g = dollGroup(key);
  return rows.filter((r) => {
    if (r.slot !== g) return false;
    if (g !== "FINGER" && g !== "TRINKET") return true;
    const mine = doll[key];
    const rep = (r.replaces || [])[0];
    // id and suffix: two copies of a ring can carry different suffixes
    return rep ? mine && rep.id === mine.id && (rep.variant || "") === (mine.variant || "") : !mine;
  });
}
function dollSlot(key, side, doll, rows, open) {
  const it = doll[key], ups = upgradesFor(key, doll, rows), best = ups[0];
  return `<button class="doll-slot ${side} ${open === key ? "open" : ""}" data-slot="${key}" type="button">
    ${dollIcon(it)}
    <span class="doll-text">
      ${it ? `<span class="doll-name q${it.quality}">${esc(it.name)}</span>
        <span class="doll-sub">${it.ilvl || ""}${it.enchant ? ` <span class="doll-ench">${esc(it.enchant)}</span>` : ""}</span>`
        : `<span class="doll-name empty">${DOLL_NAME[key]}</span>`}
      ${best ? `<span class="doll-up">▲ +${best.gain} · ${plain(best.item.price + (best.with ? best.with.price : 0))}${ups.length > 1 ? ` <em>${ups.length} options</em>` : ""}</span>` : ""}
    </span>
  </button>`;
}
let upSortNote = "best gain per gold first";
function upgradeList(filter, doll, rows) {
  const list = filter ? upgradesFor(filter, doll, rows) : rows;
  const it = filter && doll[filter];
  const head = filter
    ? `<div class="up-filter"><span>${DOLL_NAME[filter]}${it ? ` · wearing <span class="q${it.quality}">${esc(it.name)}</span>` : " · empty"}</span>
        <button type="button" class="up-clear" data-clear title="Show every slot">✕</button></div>`
    : `<div class="up-filter all"><span>All slots · ${upSortNote}</span></div>`;
  if (!list.length) return head + emptyState("Nothing better listed", "No item clears the minimum gain with these filters.");
  return head + `<ol class="up-list">${list.slice(0, 60).map((r) => { const x = r.item; return `<li>
    ${icon({ id: x.id, variant: x.variant, name: x.name, icon: x.icon, quality: x.quality })}
    <div class="up-main">
      <a class="adv-item q${x.quality}" href="${itemHref(x)}">${esc(x.name)}</a>
      <div class="item-sub">${filter ? "" : `${SLOT_NAME[r.slot] || r.slot} · `}${x.req_level > 1 ? `lvl ${x.req_level} · ` : ""}${statLine(x)}${r.ahead ? ` · <span class="tag tag-hot">level ${Math.max(x.req_level, r.with ? r.with.req_level : 0)}</span>` : ""}</div>
      ${r.with ? `<div class="item-sub">${money(x.price)} ${factionName(x.house)} · with <a class="q${r.with.quality}" href="${itemHref(r.with)}">${esc(r.with.name)}</a> · ${r.with.req_level > 1 ? `lvl ${r.with.req_level} · ` : ""}${statLine(r.with)} · ${money(r.with.price)} ${factionName(r.with.house)}</div>` : ""}
      <div class="up-deltas">${r.health ? `<span>${signed(r.health)} health</span>` : ""}${r.mana ? `<span>${signed(r.mana)} mana</span>` : ""}${r.spirit ? `<span>${signed(r.spirit)} spirit</span>` : ""}${[...(x.flags || []), ...(r.unscored || []).map((k) => `${(STAT_FULL[k] || k.replace(/_/g, " ")).toLowerCase()} not scored`)].map((f) => `<span class="vol">${esc(f)}</span>`).join("")}</div>
    </div>
    <div class="up-num"><div class="line"><b>+${r.gain}</b><small>${r.per_gold}/g</small></div><div class="line">${money(x.price + (r.with ? r.with.price : 0))}<small>${r.with ? "for both" : factionName(x.house)}</small></div></div>
  </li>`; }).join("")}</ol>${list.length > 60 ? `<p class="fine">Top 60 of ${list.length}. Raise the minimum gain or set a max price to narrow it.</p>` : ""}`;
}
const SLOT_NAME = { HEAD: "Head", NECK: "Neck", SHOULDER: "Shoulder", BACK: "Back", CHEST: "Chest", WRIST: "Wrist", HAND: "Hands",
  WAIST: "Waist", LEGS: "Legs", FEET: "Feet", FINGER: "Ring", TRINKET: "Trinket", MAIN_HAND: "Main hand", OFF_HAND: "Off hand", RANGED: "Relic / ranged" };
const DOLL_STATS = [["health", "Health", "hp"], ["power", "Mana", "mana"], ["strength", "Strength", "str"], ["agility", "Agility", "agi"],
  ["stamina", "Stamina", "sta"], ["intellect", "Intellect", "int"], ["spirit", "Spirit", "spi"], ["attack_power", "Attack power", "ap"], ["melee_crit", "Crit", "crit"]];
const INV_NAME = { HEAD: "head", NECK: "neck", SHOULDER: "shoulder", CLOAK: "back", CHEST: "chest", ROBE: "robe", WRIST: "wrist",
  HAND: "hands", WAIST: "waist", LEGS: "legs", FEET: "feet", FINGER: "rings", TRINKET: "trinkets", TWOHWEAPON: "two-handers",
  WEAPON: "one-handers", WEAPONMAINHAND: "main-hand weapons", HOLDABLE: "off-hand items", SHIELD: "shields", RANGED: "ranged", RELIC: "idols" };
function checkedLine() {
  return `<p class="fine up-checked" title="Solved from 663 fixed-stat items: one budget column reproduces Blizzard's stats for 100% of each slot's items.">Suffix stats are exact for every slot except trinkets, idols, thrown and off-hand weapons (≈).</p>`;
}
// specLabel is the spec picker's face: the spec's spell icon and name.
function specLabel(key) {
  const sp = (upSpecs || []).find((x) => x.key === key);
  return sp ? `<img src="${esc(sp.icon)}" alt=""><span>${esc(sp.name)}</span><i aria-hidden="true">▾</i>` : `<span>Spec</span><i aria-hidden="true">▾</i>`;
}
// A click outside the spec picker closes it.
document.addEventListener("click", (e) => { const p = $("#up-spec"); if (p?.open && !p.contains(e.target)) p.open = false; });
let upGen = 0; // bumped by every Upgrades request and page render
// fromModel: the model set this weight (it isn't the preset's fixed value).
const fromModel = (d, k) => !!d.model && d.base_weights && k in d.base_weights && d.base_weights[k] !== d.preset.weights[k];
// modelLine explains the Restoration weights: the sheet they came from and what each is made of.
function modelLine(m) {
  if (m.kind === "feral") return feralLine(m);
  if (m.kind === "prot") return protLine(m);
  const r = m.result, p = m.profile, x = r.Per10, sh = m.sheet, n = (v) => (+v).toFixed(2);
  let head, gains;
  if (p.Mode === "drink") {
    head = `${p.PullSec} s pulls, ${p.GapSec} s between, ${p.CPM} casts a minute): ${r.DrinkSec > 0 ? `about <b>${r.DrinkSec.toFixed(1)} s drinking per pull</b>` : "<b>no drinking</b>, mana to spare"}`;
    gains = `Drinking saved per pull: +10 healing ${n(x.hp)} s · +10 Spirit ${n(x.spirit)} s · +10 MP5 ${n(x.mp5)} s · +10 Intellect ${n(x.int)} s · +1% crit ${n(x.crit)} s`;
  } else {
    head = `pulls of ${p.PullSecs[0]}–${p.PullSecs[p.PullSecs.length - 1]} s at ${p.CPM} casts a minute; drinking between them is expected): ${r.ManaLastsSec < 0 || r.ManaLastsSec >= p.PullSecs[p.PullSecs.length - 1] ? "<b>your mana never runs out</b> on these pulls" : `your mana runs out after about <b>${Math.round(r.ManaLastsSec)} s</b>`}`;
    gains = `More healing over those pulls: +10 healing ${n(x.hp)}% · +10 Spirit ${n(x.spirit)}% · +10 MP5 ${n(x.mp5)}% · +10 Intellect ${n(x.int)}% · +1% crit ${n(x.crit)}%`;
  }
  return `<p class="fine up-model"><b>${esc(p.Name)}</b> (${head}. ${gains}.
    Per point against 1 healing: Spirit ${n(r.Spirit)} · Intellect ${n(r.Int)} · MP5 ${n(r.MP5)} · crit ${n(r.Crit)} per 1%. From level ${sh.level}, ${Math.round(sh.mana)} mana, ${Math.round(sh.int)} Int, ${Math.round(sh.spirit)} Spi,
    +${Math.round(sh.hp)} healing, ${Math.round(sh.mp5)} MP5, ${n(sh.crit)}% crit; ${esc(m.talents)}.</p>`;
}
// feralLine explains the Feral weights: the fight, the Cat Form values and each weight.
function feralLine(m) {
  const r = m.result, p = m.profile, sh = m.sheet, n = (x) => (+x).toFixed(2);
  const fight = `target ${p.Delta > 0 ? "+" + p.Delta : p.Delta === 0 ? "your level" : p.Delta}, ${Math.round(p.Behind * 100)}% from behind${p.Rake ? ", Rake" : ""}, ${p.RipShare >= 1 ? "Rip finishers" : p.RipShare > 0 ? `Rip ${Math.round(p.RipShare * 100)}% of finishers` : "Bite finishers"}`;
  return `<p class="fine up-model"><b>${esc(p.Name)}</b> (${fight}): about <b>${Math.round(r.DPS)} DPS</b> in cat. Per point, against 1 attack power:
    Strength ${n(r.Str)} · Agility ${n(r.Agi)} · crit ${n(r.Crit)} per 1% · hit ${n(r.Hit)} per 1% · weapon DPS ${n(r.WeaponDPS)} per 1 DPS
    (expertise ${n(r.Exp)}, haste ${n(r.Haste)} per 1%: no item listed carries them). Cat Form from your sheet: ${Math.round(sh.ap)} AP,
    ${n(sh.crit)}% crit, ${n(sh.hit)}% hit, ${n(sh.wdps)} weapon DPS, target armor ${Math.round(sh.armor)}; ${esc(m.talents)}.</p>`;
}
// protLine explains the Protection weights: the fight, the damage and survival behind them.
function protLine(m) {
  const r = m.result, p = m.profile, sh = m.sheet, n = (x) => (+x).toFixed(2);
  const names = { white: "white hits", seal: "Seal of Fury", judgement: "Judgement", strike: "Holy Strike", shield: "Holy Shield", aura: "Retribution Aura", consecration: "Consecration" };
  const parts = Object.entries(r.Parts).filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]).map(([k, v]) => `${names[k] || k} ${Math.round(100 * v / r.DPS)}%`).join(", ");
  return `<p class="fine up-model"><b>${esc(p.Name)}</b> (${p.Targets} mob${p.Targets === 1 ? "" : "s"}, ${p.Delta ? `+${p.Delta} level${p.Delta === 1 ? "" : "s"}` : "your level"}): about <b>${Math.round(r.DPS)} DPS</b> (${parts}),
    ${Math.round(r.BlockChance)}% block, Consecration up ${Math.round(100 * r.ConsUptime)}% of the time on your mana. 1% longer alive counts as ${+p.Survival.toFixed(2)}% damage.
    Per point against 1 spell power: Stamina ${n(r.Sta)} · Strength ${n(r.Str)} · Agility ${n(r.Agi)} · Intellect ${n(r.Int)} · weapon DPS ${n(r.WeaponDPS)} · +1 hit a second at the same DPS ${n(r.Hits)} · 100 armor ${n(100 * r.Armor)} · block value ${n(r.Block)}.
    ${m.weapon === "twohand" ? `<b>Two-hander</b>: no blocking, Holy Shield or Seal of Fury absorb. ${m.shield ? "The shield you wear isn't counted against two-handers. " : ""}` : m.shield ? "" : `<b>No shield on</b>: weights are for a one-hander and shield, and having a shield is worth ${Math.round(r.ShieldBonus)} before its stats. `}From level ${sh.level}, ${Math.round(sh.hp)} health, ${Math.round(sh.mana)} mana,
    ${Math.round(sh.sp)} spell power, ${Math.round(sh.ap)} AP, ${Math.round(sh.armor)} armor; ${esc(m.talents)}. Blessing of Wisdom, mob counts and how hard they hit are assumptions.</p>`;
}
const SURVIVAL = { dungeon: 1, questing: 0.5, boss: 1 }; // the server's defaults (upgrade.ProtProfiles)
async function renderUpgrades() {
  upGen++;
  const f = { content: store.get("upContent", "dungeon"), preset: store.get("upPreset", "feral"), buyOnce: store.get("upBuyOnce", false), character: store.get("upChar", "Sine Wave"), ahead: store.get("upAhead", false), minGain: store.get("upMinGain", 3), maxPrice: store.get("upMaxPrice", ""), survival: store.get("upSurvival", {}), weapon: store.get("upWeapon", ""), light: store.get("upLight", false) };
  if (f.character === "sine-wave") f.character = "Sine Wave";
  let open = "";
  $("#view").innerHTML = `
    <form class="up-form" id="up-form">
      <label>Character <input name="character" value="${esc(f.character)}" size="16" placeholder="First Last"></label>
      <input type="hidden" name="preset" value="${esc(f.preset)}">
      <details class="up-spec" id="up-spec"><summary aria-label="Spec">${specLabel(f.preset)}</summary><div class="up-spec-menu" role="listbox"></div></details>
      <label class="up-content" ${f.preset === "resto" ? "hidden" : ""} title="Feral and Protection weights are worked out from your sheet for this kind of content: the target's level, how many there are and how you fight them. Restoration picks its content from your level.">Content <select name="content">${Object.entries(CONTENT).map(([k, v]) => `<option value="${k}" ${f.content === k ? "selected" : ""}>${v}</option>`).join("")}</select></label>
      <label class="up-weapon" ${f.preset === "prot" ? "" : "hidden"} title="Two-hander: usual while levelling in Retribution talents. 1H + shield: for tanking. As worn: whichever the armory shows. Weights and the weapons listed both follow it.">Weapon <select name="weapon">${Object.entries({ "": "As worn", twohand: "Two-hander", shield: "1H + shield" }).map(([k, v]) => `<option value="${k}" ${f.weapon === k ? "selected" : ""}>${v}</option>`).join("")}</select></label>
      <label class="up-survival" ${f.preset === "prot" ? "" : "hidden"} title="How much 1% longer alive is worth, in % damage. Kept for each kind of content; empty goes back to the default.">Survival <input name="survival" type="number" min="0" max="5" step="0.1" value="${esc(String(f.survival[f.content] ?? ""))}" placeholder="${SURVIVAL[f.content]}" style="width:4em"></label>
      <label class="up-light" ${f.preset === "prot" ? "" : "hidden"} title="Off: mail and plate only (cloaks are always listed). On: also cloth and leather that beat what you wear."><input type="checkbox" name="light" ${f.light ? "checked" : ""}> Cloth and leather</label>
      <label title="Biggest upgrade first instead of the most per gold, and skip items more than 10 levels below you: buy once, not every few levels."><input type="checkbox" name="buyOnce" ${f.buyOnce ? "checked" : ""}> Buy once</label>
      <label><input type="checkbox" name="ahead" ${f.ahead ? "checked" : ""}> include the next 3 levels</label>
      <label>Min gain <input name="minGain" type="number" step="1" value="${esc(String(f.minGain))}" style="width:4em"></label>
      <label>Max price <input name="maxPrice" type="number" step="0.1" placeholder="gold" value="${esc(String(f.maxPrice))}" style="width:5em"></label>
      <button class="btn">Load</button>
      <span class="up-help" tabindex="0" aria-label="How to use this">?<span class="up-tip" role="tooltip">
        <b>Name</b> as on the armory, e.g. Sine Wave.<br>
        <b>Spec</b>: the gear compared is what you logged out in, so log out in that spec's set.<br>
        <b>Gain</b> = stat points over what you wear. <b>Buy once</b>: biggest upgrade first, nothing more than 10 levels below you; off: most gain per gold.<br>
        <b>Click a slot</b> to filter, ✕ to clear.<br>
        <b>≈</b> suffix stats not yet checked on real gear.</span></span>
      <span class="tag tag-new">preview</span>
    </form>
    <div id="up-out" aria-live="polite"></div>`;
  const form = $("#up-form");
  // The spec picker: specs come from the server, so a new spec needs no change here.
  const picker = $("#up-spec");
  const drawSpecs = () => {
    picker.querySelector("summary").innerHTML = specLabel(form.preset.value);
    picker.querySelector(".up-spec-menu").innerHTML = (upSpecs || []).map((sp) => `<button type="button" role="option" data-spec="${esc(sp.key)}" aria-selected="${sp.key === form.preset.value}">
      <img src="${esc(sp.icon)}" alt=""><span>${esc(sp.name)}</span></button>`).join("");
  };
  picker.addEventListener("click", (e) => {
    const b = e.target.closest("[data-spec]");
    if (!b) return;
    picker.open = false;
    if (form.preset.value === b.dataset.spec) return;
    form.preset.value = b.dataset.spec;
    form.querySelector(".up-content").hidden = b.dataset.spec === "resto"; // Restoration picks content by level
    form.querySelector(".up-survival").hidden = form.querySelector(".up-weapon").hidden = form.querySelector(".up-light").hidden = b.dataset.spec !== "prot";
    drawSpecs();
    load();
  });
  if (upSpecs) drawSpecs();
  else api("/api/upgrades/specs").then((list) => { upSpecs = list; if (picker.isConnected) drawSpecs(); }).catch(() => {});
  let d;
  const draw = () => {
    const out = $("#up-out"), c = d.character, doll = c.doll || {}, rows = d.rows || [];
    upSortNote = f.buyOnce ? `biggest upgrade first · level ${Math.max(1, c.level - 10)}+` : "best gain per gold first";
    out.innerHTML = `<div class="up-layout">
      <section class="doll">
        ${c.render ? `<img class="doll-render" src="${esc(c.render)}" alt="">` : ""}
        <header class="doll-head">${crest(c.faction)}
          <div><h2>${esc(c.name)}${c.surname ? ` ${esc(c.surname)}` : ""}</h2>
          <div class="doll-meta"><b>${c.equipped_item_level} ilvl</b> · ${c.level} ${esc(c.race)} ${esc(c.class)}</div></div>
        </header>
        <div class="doll-grid">
          <div class="doll-col">${DOLL_LEFT.map((k) => dollSlot(k, "left", doll, rows, open)).join("")}</div>
          <div class="doll-mid"></div>
          <div class="doll-col">${DOLL_RIGHT.map((k) => dollSlot(k, "right", doll, rows, open)).join("")}</div>
        </div>
        <div class="doll-bottom">${DOLL_BOTTOM.map((k, i) => dollSlot(k, i === 0 ? "right" : "left", doll, rows, open)).join("")}</div>
        <div class="doll-stats">${DOLL_STATS.filter(([k]) => c.stats[k] != null).map(([k, label, cls]) => `<div class="doll-stat ${cls}"><b>${k === "melee_crit" ? `${c.stats[k].toFixed(1)}%` : count(c.stats[k])}</b><span>${label}</span></div>`).join("")}</div>
      </section>
      <aside class="panel up-side">
        <h3 class="panel-title">Upgrades <span class="aside">${count(d.candidates)} usable items listed</span></h3>
        <form class="up-weights" id="up-weights" title="Points per stat point (weapon: per DPS). Hover a stat for where its weight comes from; edits are kept in this browser.">
          <span class="up-weights-name">${esc(d.preset.name)}</span>
          ${WEIGHT_ORDER.filter((k) => k in d.weights).map((k) => `<label title="${esc(fromModel(d, k) ? `worked out from your sheet for ${d.model.profile.Name.toLowerCase()} content (see below)` : d.preset.sources[k] || "")}">${STAT_SHORT[k] || k}<input name="${k}" type="number" min="0" max="100" step="0.1" value="${weightText(d.weights[k])}"></label>`).join("")}
          <button type="button" class="up-reset" title="Back to the preset's weights">reset</button>
        </form>
        ${d.model ? modelLine(d.model) : ""}
        ${checkedLine()}
        <div id="up-list">${upgradeList(open, doll, rows)}</div>
      </aside></div>`;
    out.querySelectorAll(".doll-slot").forEach((b) => b.addEventListener("click", () => { open = open === b.dataset.slot ? "" : b.dataset.slot; draw(); }));
    out.querySelector("[data-clear]")?.addEventListener("click", () => { open = ""; draw(); });
    const wf = $("#up-weights");
    wf.addEventListener("change", () => {
      const edited = {};
      for (const el of wf.querySelectorAll("input")) if (el.value !== "" && +el.value !== +weightText((d.base_weights || d.preset.weights)[el.name])) edited[el.name] = +el.value; // compared as shown
      store.set(weightsKey(f.preset), edited);
      load();
    });
    wf.querySelector(".up-reset").addEventListener("click", () => { store.set(weightsKey(f.preset), {}); load(); });
  };
  const load = async (fresh = false) => {
    f.character = form.character.value.trim(); f.preset = form.preset.value; store.set("upPreset", f.preset);
    if (form.content.value !== f.content) { // each kind of content keeps its own Survival
      f.content = form.content.value;
      form.survival.value = f.survival[f.content] ?? "";
      form.survival.placeholder = SURVIVAL[f.content];
    } else {
      const v = form.survival.value;
      if (v === "") delete f.survival[f.content]; else f.survival[f.content] = Math.min(5, Math.max(0, +v));
      store.set("upSurvival", f.survival);
    }
    f.weapon = form.weapon.value; store.set("upWeapon", f.weapon);
    f.light = form.light.checked; store.set("upLight", f.light);
    store.set("upContent", f.content); f.buyOnce = form.buyOnce.checked; store.set("upBuyOnce", f.buyOnce); f.ahead = form.ahead.checked; f.minGain = form.minGain.value; f.maxPrice = form.maxPrice.value;
    store.set("upChar", f.character); store.set("upAhead", f.ahead); store.set("upMinGain", f.minGain); store.set("upMaxPrice", f.maxPrice);
    const out = $("#up-out");
    out.innerHTML = `<div class="panel"><div class="empty-state">Loading ${esc(f.character)} from the armory and scoring the auction house…</div></div>`;
    // Filters can change while a request is out: only the latest one may draw, and none once the
    // page has been left or re-rendered (renderUpgrades bumps upGen too).
    const gen = ++upGen;
    let res;
    try {
      const wq = Object.entries(store.get(weightsKey(f.preset), {})).map(([k, v]) => `&w_${k}=${encodeURIComponent(v)}`).join("");
      res = await api(`/api/upgrades?character=${encodeURIComponent(f.character)}${fresh ? "&fresh=1" : ""}&preset=${encodeURIComponent(f.preset)}&content=${encodeURIComponent(f.content)}${f.preset === "prot" ? `&survival=${encodeURIComponent(f.survival[f.content] ?? "")}&weapon=${f.weapon}&light=${f.light ? 1 : 0}` : ""}&buy_once=${f.buyOnce ? 1 : 0}&ahead=${f.ahead ? 1 : 0}&min_gain=${encodeURIComponent(f.minGain)}&max_price=${encodeURIComponent(f.maxPrice)}${wq}`);
    } catch (err) {
      if (gen === upGen && out.isConnected) out.innerHTML = `<div class="panel">${emptyState("Couldn't load that character", esc(err.message))}</div>`;
      return;
    }
    if (gen !== upGen || !out.isConnected) return; // superseded
    d = res;
    draw();
  };
  form.addEventListener("submit", (e) => { e.preventDefault(); load(true); }); // Load: always from the armory
  form.addEventListener("change", (e) => { if (e.target.type === "checkbox" || e.target.name === "preset" || e.target.name === "content" || e.target.name === "weapon" || e.target.name === "survival") load(); });
  load();
}
/* tracker: sets bought piece by piece, each piece when it's at or under its usual price */
const TRACK_STATUS = {
  buy: ["Buy now", "good", "At or under its usual price"],
  some: ["Buy some", "good", "Part of what you need is at or under the usual price"],
  wait: ["Wait", "", "Dearer than usual right now"],
  none: ["None listed", "", ""],
  unknown: ["No history", "", "Too few scans with this item to know its usual price"],
};
const goldInput = (c) => c ? String(+(c / 10000).toFixed(4)) : "";
// A week of the lowest price, with the buy price dashed.
function trackSpark(r) {
  const pts = r.chart;
  if (pts.length < 2) return "";
  const W = 120, H = 30, t0 = pts[0][0], t1 = pts[pts.length - 1][0];
  // The dearest tenth is cut off: one hour with a single silly listing would flatten the rest.
  const sorted = pts.map((p) => p[1]).sort((a, b) => a - b);
  const lo = Math.min(sorted[0], r.usual || Infinity), hi = Math.max(sorted[Math.floor((sorted.length - 1) * 0.9)], r.usual, lo + 1);
  const x = (t) => 2 + ((t - t0) / Math.max(1, t1 - t0)) * (W - 4);
  const y = (v) => 2 + (1 - (Math.min(hi, v) - lo) / (hi - lo)) * (H - 4);
  return `<svg class="spark" viewBox="0 0 ${W} ${H}" role="img" aria-label="Lowest price over 7 days, from ${plain(sorted[0])} to ${plain(sorted[sorted.length - 1])}">
    ${r.usual ? `<line x1="2" x2="${W - 2}" y1="${y(r.usual).toFixed(1)}" y2="${y(r.usual).toFixed(1)}"/>` : ""}
    <path d="${pts.map(([t, v], i) => `${i ? "L" : "M"}${x(t).toFixed(1)} ${y(v).toFixed(1)}`).join("")}"/></svg>`;
}
function trackRow(l, r) {
  const done = r.status === "done";
  const [label, cls, why] = TRACK_STATUS[r.status] || ["", "", ""];
  const have = r.need === 1
    ? `<label class="track-tick"><input type="checkbox" data-have ${done ? "checked" : ""} aria-label="I have ${esc(r.name)}"></label> <span class="track-qty">of <input type="number" min="1" step="1" value="1" data-need aria-label="How many ${esc(r.name)} you need"></span>`
    : `<span class="track-qty"><input type="number" min="0" step="1" value="${r.have}" data-have-n aria-label="How many ${esc(r.name)} you have"> / <input type="number" min="1" step="1" value="${r.need}" data-need aria-label="How many ${esc(r.name)} you need"></span>`;
  const offers = r.offers.map((o) => r.need > 1 ? `${count(o.units)} on ${factionName(o.faction)} up to ${plain(o.up_to)}` : `on ${factionName(o.faction)}`).join(", ");
  // Prices come hourly; older ones (a stalled feed) say so rather than passing for current.
  const old = r.best && Date.now() / 1000 - r.as_of > 2 * 3600 ? `<span class="sub-num">${r.as_of ? ago(r.as_of) : "over a week old"}</span>` : "";
  return `<tr class="${done ? "track-done" : ""}" data-item="${r.item}">
    <td>${have}</td>
    <td>${hordeItem({ [r.item]: r }, r.item)}</td>
    <td data-label="Now">${done ? "—" : `${money(r.best)}${r.best && r.where !== "horde" ? ` <span class="sub-num">${factionName(r.where)}</span>` : ""}${old}`}</td>
    <td data-label="Buy at or under">${done ? "—" : money(r.usual)}</td>
    <td data-label="Verdict">${done ? `<span class="fine">Got it</span>` : `<span class="track-tag ${cls}" title="${esc(why)}">${label}</span>${offers ? `<span class="sub-num">${offers}</span>` : ""}`}</td>
    <td data-label="You paid"><input class="track-paid" inputmode="decimal" value="${goldInput(r.paid)}" placeholder="–" data-paid aria-label="Gold paid for ${esc(r.name)}"> g</td>
    <td class="track-spark">${trackSpark(r)}</td>
    <td><button type="button" class="linkish" data-remove aria-label="Remove ${esc(r.name)}">Remove</button></td>
  </tr>`;
}
function trackList(l, alerts) {
  const total = l.rows.length, got = total - l.remaining;
  const ready = l.rows.filter((r) => r.status === "buy" || r.status === "some").length;
  const w = l.whole;
  const stat = (k, v, sub = "") => `<div><dt>${k}</dt><dd>${v}${sub ? `<span class="fine">${sub}</span>` : ""}</dd></div>`;
  // At most what the finished one costs is worth spending on what's left.
  const note = l.cheaper ? `<p class="track-note">The finished ${esc(w.name)} is ${plain(w.cost)}${w.need > 1 ? ` for ${w.need}` : ""}: cheaper than buying what's left now (${plain(l.now)}).</p>`
    : l.remaining === 0 && total ? `<p class="track-note">You have everything.</p>` : "";
  return `<section class="track" data-list="${l.id}">
    <div class="track-head">
      <h3>${esc(l.name)} <span class="fine">${got} of ${total}${ready ? ` · ${ready} to buy now` : ""}</span></h3>
      <div class="track-opts">
        <label title="The buy price is the median lowest price over this long. A day keeps up with a climbing market.">Usual price over
          <select data-hours>${[[24, "1 day"], [72, "3 days"], [168, "7 days"]].map(([h, t]) => `<option value="${h}" ${h === l.hours ? "selected" : ""}>${t}</option>`).join("")}</select></label>
        ${alerts ? `<label><input type="checkbox" data-alerts ${l.quiet ? "" : "checked"}> Push alerts</label>` : `<span class="fine">Push alerts are off: no alert address is configured</span>`}
        <button type="button" class="linkish" data-delete>Delete list</button>
      </div>
    </div>
    <dl class="track-stats">
      ${stat("Spent", money(l.spent))}
      ${stat("Left, buying now", l.remaining ? money(l.now) : "—", l.now_ok ? "" : " not all listed")}
      ${stat("Left, at usual prices", l.remaining ? money(l.at_usual) : "—", l.usual_ok ? "" : " some unknown")}
      ${w ? stat(`${w.need > 1 ? `${w.need} × ` : ""}${esc(w.name)}, finished`, money(w.cost, { zero: "none listed" }), !w.cost_ok && w.best ? " not enough listed" : l.whole_net ? ` sells for ${plain(l.whole_net)} after the cut` : "") : ""}
    </dl>
    ${note}
    <div class="scroll-x"><table class="mini flips track-table">
      <thead><tr><th>Have</th><th>Item</th><th>Now</th><th>Buy at or under</th><th>Verdict</th><th>You paid</th><th>7 days</th><th></th></tr></thead>
      <tbody>${l.rows.map((r) => trackRow(l, r)).join("") || `<tr><td colspan="8">${emptyState("Nothing on this list", "Add an item below.")}</td></tr>`}</tbody>
    </table></div>
    <div class="track-find"><input type="search" data-find="${l.id}" placeholder="Add an item to this list" autocomplete="off" aria-label="Add an item to ${esc(l.name)}"><div class="track-hits" hidden></div></div>
  </section>`;
}
let trackGen = 0;
function renderTracker() {
  const gen = ++trackGen;
  $("#view").innerHTML = `
    <section class="panel">
      <div class="panel-head"><div>
        <h2 class="panel-title">Tracker</h2>
        <p class="flips-lede">Collect a set piece by piece. Tick what you have; the rest is marked as soon as it's at or under its usual price, on Horde or Blackwater.</p>
      </div></div>
      <div id="track-out" aria-live="polite"><div class="empty-state">Loading your lists…</div></div>
      <div class="track-find track-new"><input type="search" data-find="new" placeholder="What are you building? A deck, a craft or any item" autocomplete="off" aria-label="Start a list for an item"><div class="track-hits" hidden></div></div>
      <div class="track-decks" id="track-decks"></div>
      <p class="track-err" id="track-err" role="alert" hidden></p>
    </section>`;
  const root = $("#view > .panel"), out = $("#track-out"), err = $("#track-err");
  const alive = () => gen === trackGen && out.isConnected;
  let d = null, seq = 0;
  const load = async () => {
    const n = ++seq;
    const res = await api("/api/tracker");
    if (!alive() || n !== seq) return;
    d = res;
    $("#track-decks").innerHTML = d.decks.length ? `<span class="fine">Start a deck:</span> ${d.decks.map((k) => `<button type="button" class="chip" data-new="${k.id}">${esc(k.name)}</button>`).join("")}` : "";
    draw();
  };
  // A redraw replaces the inputs and buttons, so it waits until nobody is typing in one or pressing one:
  // pressing Remove right after typing an amount saves the amount, and that redraw would eat the click.
  let waiting = false, pressed = false;
  const typing = () => {
    const a = document.activeElement;
    return out.contains(a) && (a.matches("input:not([type=checkbox])") || !!a.closest(".track-find"));
  };
  const draw = () => {
    waiting = pressed || typing();
    if (!waiting) out.innerHTML = d.lists.map((l) => trackList(l, d.alerts)).join("") || emptyState("No lists yet", "Start a deck below, or search for what you're building.");
  };
  // Not at once: leaving an input by clicking a button must not replace that button mid-click.
  out.addEventListener("focusout", () => setTimeout(() => { if (waiting && alive()) draw(); }, 300));
  // Not a select: its own popup can swallow the release.
  out.addEventListener("pointerdown", (e) => { pressed = !e.target.closest("select"); });
  const release = () => {
    if (!alive()) { document.removeEventListener("pointerup", release); document.removeEventListener("pointercancel", release); return; }
    if (pressed) setTimeout(() => { pressed = false; if (waiting && alive()) draw(); }, 50); // after its click
  };
  document.addEventListener("pointerup", release);
  document.addEventListener("pointercancel", release);
  // Every change is saved on the server, then the lists are priced again.
  const act = async (fn) => {
    err.hidden = true;
    try { await fn(); await load(); } catch (e) {
      if (!alive()) return;
      err.textContent = `That didn't work: ${e.message}`; err.hidden = false;
      load().catch(() => {});
    }
  };
  const listOf = (el) => d?.lists.find((l) => l.id === +el.closest("[data-list]")?.dataset.list);
  const change = (l, body) => act(() => api(`/api/tracker/${l.id}`, "PATCH", body));
  root.addEventListener("change", (e) => {
    const t = e.target, l = listOf(t);
    if (!l || t.dataset.find) return;
    if (t.matches("[data-hours]")) return change(l, { hours: +t.value });
    if (t.matches("[data-alerts]")) return change(l, { quiet: !t.checked });
    const r = l.rows.find((x) => x.item === +t.closest("[data-item]")?.dataset.item);
    if (!r) return;
    const it = { item: r.item }; // only what changed: the rest may have been edited since the last load
    if (t.matches("[data-have]")) it.have = t.checked ? r.need : 0;
    if (t.matches("[data-have-n]")) it.have = Math.max(0, Math.round(+t.value || 0));
    if (t.matches("[data-need]")) it.need = Math.max(1, Math.round(+t.value || 1));
    if (t.matches("[data-paid]")) {
      const g = +(t.value.trim().replace(",", ".") || 0);
      if (!(g >= 0)) { err.textContent = "Type what you paid in gold, e.g. 9.5"; err.hidden = false; return; }
      it.paid = Math.round(g * 10000);
    }
    change(l, { set: it });
  });
  let timer, find = 0;
  root.addEventListener("input", (e) => {
    const box = e.target.closest("[data-find]");
    if (!box) return;
    clearTimeout(timer);
    const hits = box.nextElementSibling, q = box.value.trim(), n = ++find;
    if (q.length < 2) { hits.hidden = true; return; }
    timer = setTimeout(async () => {
      let rows = [];
      try { rows = (await api(`/api/tracker/search?${new URLSearchParams(box.dataset.find === "new" ? { q, new: 1 } : { q })}`)).rows || []; } catch { /* shown as no match */ }
      if (n !== find || !alive()) return;
      hits.innerHTML = rows.map((r) => `<button type="button" data-pick="${r.id}">${icon({ ...r, id: 0 })}<span class="q${r.quality}">${esc(r.name)}</span>${r.where && r.where !== "horde" ? `<span class="sub-num">${factionName(r.where)}</span>` : ""}${r.min ? money(r.min) : `<span class="money fine">not listed</span>`}</button>`).join("") || `<p class="fine">No item matches</p>`;
      hits.hidden = false;
    }, 220);
  });
  root.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && e.target.matches("[data-have-n], [data-need], [data-paid]")) return e.target.blur(); // saves and redraws
    if (e.key !== "Escape") return;
    const f = e.target.closest(".track-find");
    if (f) { find++; $(".track-hits", f).hidden = true; $("input", f).focus(); }
  });
  root.addEventListener("click", (e) => {
    const t = e.target;
    const start = t.closest("[data-new]");
    if (start) return act(() => api("/api/tracker", "POST", { item: +start.dataset.new }));
    const pick = t.closest("[data-pick]");
    if (pick) {
      const f = pick.closest(".track-find"), box = $("input", f), item = +pick.dataset.pick;
      const l = listOf(pick);
      box.value = ""; $(".track-hits", f).hidden = true; pick.blur();
      if (!l) return act(() => api("/api/tracker", "POST", { item }));
      if (l.rows.some((r) => r.item === item)) return;
      return change(l, { set: { item, need: 1, have: 0, paid: 0 } });
    }
    const l = listOf(t);
    if (!l) return;
    if (t.closest("[data-remove]")) return change(l, { remove: +t.closest("[data-item]").dataset.item });
    if (t.closest("[data-delete]") && confirm(`Delete the ${l.name} list, with what you ticked and paid?`)) act(() => api(`/api/tracker/${l.id}`, "DELETE"));
  });
  const refresh = () => load().catch((e) => { if (alive()) { if (d) return; out.innerHTML = emptyState("Can't load your lists", esc(e.message)); } });
  refresh();
  // New prices come hourly; don't redraw under someone typing.
  const poll = setInterval(() => {
    if (!alive()) return clearInterval(poll);
    if (!root.contains(document.activeElement) || !document.activeElement.matches("input, select")) refresh();
  }, 60 * 1000);
}

/* router */
/* professions: every recipe of a profession, costed from Horde materials and priced per house */
const PROF_STATE = {
  priced: "", variable: "Random suffixes: profit unknown",
  bop: "Binds on pickup", ambiguous: "Listings ended, none known sold", no_purchases: "No purchases in 14 days", no_data: "No trades on record here",
};
const PROF_STATE_SHORT = { priced: "", variable: "variable", bop: "BoP", ambiguous: "unclear", no_purchases: "no buyers", no_data: "no data" };
let profGen = 0;
const houseShort = (h) => (h.name || h.faction || "").replace(/ Auction House$/, "");
// skillClass is the colour the trainer window shows for a recipe at this skill: "" when unknown.
function skillClass(r, skill) {
  if (!skill) return "";
  if (!r.yellow || !r.grey) return "";
  return skill >= r.grey ? "sk-grey" : skill >= r.green ? "sk-green" : skill >= r.yellow ? "sk-yellow" : "sk-orange";
}
const skillNum = (v) => v ? String(v) : `<span class="none">?</span>`;
function profProfit(h) {
  if (!h) return `<span class="none">—</span>`;
  if (!h.has_profit) return `<span class="none" title="${esc(PROF_STATE[h.state] || "")}">${esc(PROF_STATE_SHORT[h.state] || "—")}</span>`;
  return `<span class="${h.profit > 0 ? "pos" : "neg"}">${money(h.profit)}</span>`;
}
// profVerdict: craft now, only if the price recovers, or not now (judged on Horde by the server).
function profVerdict(r, d) {
  const h = r.houses[0] || {};
  switch (r.verdict) {
    case "craft": return `<span class="pos">Craft</span>`;
    case "hold": return `Only if you hold<span class="sub-num prof-odds">${esc(d.recovery.text)} within a day</span>`;
    case "no": return `<span class="none">${h.few && h.profit >= d.min ? "Too few sales" : "Not now"}</span>`;
    default: return `<span class="none" title="${esc(h.usual && !r.cost_ok ? "Not enough of a material listed on Horde" : PROF_STATE[h.state] || "")}">${esc(h.usual && !r.cost_ok ? "short" : PROF_STATE_SHORT[h.state] || "—")}</span>`;
  }
}
// profTiming: a batch's materials now against their own past 3 days.
function profTiming(g) {
  if (!g || !g.median) return "";
  if (g.state === "short") return `<p class="fine">Not enough listed on Horde for a batch of ${count(g.crafts)} now.</p>`;
  const p = Math.round(Math.abs(g.pct * 100));
  const how = p ? `${p}% ${g.pct < 0 ? "under" : "over"} their 3-day median` : "at their 3-day median";
  // Hours old (the Horde feed stalled) says so rather than passing for current.
  const old = g.at && Date.now() / 1000 - g.at > 2 * 3600 ? `, judged ${esc(ago(g.at))}` : "";
  return `<p class="fine">Materials: ${how} (a batch of ${count(g.crafts)} is ${money(g.cost)}, usually ${money(g.median)}${old}).</p>`;
}
function profDetail(r, d, items) {
  const mats = r.mats.map((m) => `<div>${count(m.qty)} × ${hordeLink(m.item, items[m.item]?.name || m.name || `Item #${m.item}`)}: ${m.ok ? money(m.cost) : `<span class="none">not enough listed</span>`}</div>`).join("");
  const houses = r.houses.map((h, i) => {
    const hi = d.houses[i];
    const vars = h.variants ? Object.entries(h.variants).sort((a, b) => b[1] - a[1]) : [];
    return `<div class="prof-house"><h4>${esc(houseShort(hi))} <span class="aside">${Math.round(hi.cut * 100)}% cut${hi.deposit_mult > 1 ? `, ${hi.deposit_mult}× deposit` : ""}</span></h4>
      <dl>
        <dt>Buyers usually pay</dt><dd>${h.usual ? `${money(h.usual)} <span class="sub-num">median of ${count(h.samples)} purchases, ${esc(h.window)}${h.few ? ", few sales" : ""}</span>` : `<span class="none">${esc(PROF_STATE[h.state] || "—")}</span>`}</dd>
        <dt>Cheapest listed</dt><dd>${h.floor ? money(h.floor) : `<span class="none">none listed</span>`}${h.usual ? `<span class="sub-num">${count(h.units_at_or_below)} at or below what buyers usually pay</span>` : ""}</dd>
        <dt>List at</dt><dd>${h.ask ? money(h.ask) : "—"}</dd>
        <dt>Profit</dt><dd>${profProfit(h)}${h.has_profit ? `<span class="sub-num">${Math.round(h.roi * 100)}% of the materials${h.dipped ? `; ${money(h.recover_profit)} at the usual price` : ""}</span>` : ""}</dd>
        <dt>Break-even</dt><dd>${moneyExact(h.break_even)}</dd>
        <dt>If the first post fails</dt><dd>${h.has_profit ? `<span class="${h.profit_failed > 0 ? "pos" : "neg"}">${money(h.profit_failed)}</span>` : "—"}<span class="sub-num">deposit ${money(h.deposit)} per ${d.deposit_hours} h post</span></dd>
        <dt>Sold per day</dt><dd>${range(h.sold_est, h.sold_lo, h.sold_hi)}</dd>
        ${vars.length ? `<dt>By suffix</dt><dd>${vars.slice(0, 8).map(([k, v]) => `${esc(k)}: ${num(v)}/d`).join(", ")}${vars.length > 8 ? `, +${vars.length - 8} more` : ""}</dd>` : ""}
      </dl></div>`;
  }).join("");
  const h = r.houses[0] || {};
  const dip = h.dipped && h.has_profit ? `<p class="fine">Listed over 10% under what buyers usually pay. How often someone paid close to the usual price within a day of a dip like this: ${esc(d.recovery.text)}. 5 hours is usually too short: the cheapest listing was back near it in under 1 in 5 (${esc(d.recovery.from)}).</p>` : "";
  const skills = `<p class="fine">Learn at ${skillNum(r.learn)}${r.yellow ? `, yellow ${r.yellow}, green ${r.green}, grey ${r.grey}` : ""}${r.source && r.source !== "?" ? ` · ${esc(r.source)}` : ""}${r.on_forever_list ? "" : " · not on the Forever pattern list"}</p>`;
  const crafts = r.cost_crafts ? `<p class="fine">The cost crafts what isn't listed: ${money(r.cost)}.</p>` : "";
  return `<div class="prof-detail-grid"><div><h4>Materials, bought on Horde</h4>${mats}${crafts}${profTiming(r.timing)}${dip}${skills}<p class="fine">Vendor pays ${money(r.vendor * r.per)} for a craft's output.</p></div>${houses}</div>`;
}
async function renderProfessions() {
  const gen = ++profGen;
  const f = {
    prof: store.get("profKey", "leatherworking"), skill: store.get("profSkill", 0), minSold: store.get("profMinSold", 0),
    all: store.get("profShowAll", false), sort: store.get("profSortBy", "verdict"), dir: store.get("profSortDir", "asc"),
  };
  // Minimum profit in gold, kept per profession; null: the server's default for it.
  const minKey = () => `profMin:${f.prof}`;
  $("#view").innerHTML = `
    <section class="panel flips-panel">
      <div class="flips-head"><div>
        <h2 class="panel-title">Professions</h2>
        <p class="flips-lede">What to craft now: buy the materials on Horde at today's prices, craft, and list on Horde at the price shown.</p>
      </div></div>
      <form class="up-form" id="prof-form">
        <label>Profession <select name="prof" id="prof-pick"><option value="${esc(f.prof)}">…</option></select></label>
        <label>My skill <input name="skill" type="number" min="0" max="350" step="1" value="${f.skill || ""}" style="width:5em"></label>
        <label>Minimum profit <input name="min" type="number" min="0" step="0.05" style="width:5em"> g</label>
        <label>Min sold/day <input name="minSold" type="number" min="0" step="1" value="${f.minSold || ""}" style="width:4.5em"></label>
        <label><input type="checkbox" name="all" ${f.all ? "checked" : ""}> Show all</label>
      </form>
      <div id="prof-out" aria-live="polite"><div class="empty-state">Pricing recipes…</div></div>
    </section>`;
  api("/api/professions").then((list) => {
    const pick = $("#prof-pick");
    if (pick && gen === profGen) pick.innerHTML = list.map((p) => `<option value="${esc(p.key)}" ${p.key === f.prof ? "selected" : ""}>${esc(p.name)} (${count(p.recipes)})</option>`).join("");
  }).catch(() => {});
  let d = null, showHidden = false;
  const open = new Set();
  const out = $("#prof-out");
  // Recipes hidden by hand (a pattern you don't have), kept in this browser.
  const hidden = new Set(store.get("profHidden", []));
  const toggleHidden = (key) => {
    const k = `${f.prof}:${key}`;
    hidden.has(k) ? hidden.delete(k) : hidden.add(k);
    store.set("profHidden", [...hidden]);
    draw();
  };
  const VERDICT_RANK = { craft: 0, hold: 1, no: 2 };
  // Craft first, then what's worth holding; the most profit first within each.
  const byVerdict = (a, b) => {
    const rank = (r) => VERDICT_RANK[r.verdict] ?? 3;
    const gain = (r) => { const h = r.houses[0] || {}; return !h.has_profit ? -Infinity : r.verdict === "hold" ? h.recover_profit : h.profit; };
    return rank(a) - rank(b) || (gain(b) === gain(a) ? 0 : gain(b) - gain(a));
  };
  const sortVal = (r) => {
    const h = r.houses[0] || {};
    switch (f.sort) {
      case "name": return r.name;
      case "cost": return r.cost_ok ? r.cost : Infinity;
      case "ask": return h.ask || -Infinity;
      case "recover": return h.has_profit && h.dipped ? h.recover_profit : -Infinity;
      case "sold": return h.sold_lo || 0;
      default: return h.has_profit ? h.profit : -Infinity;
    }
  };
  const draw = () => {
    if (!d || gen !== profGen || !out.isConnected) return;
    const items = { ...(d.items || {}) };
    for (const r of d.rows) if (!items[r.item]?.name) items[r.item] = { ...(items[r.item] || {}), name: r.name, quality: items[r.item]?.quality ?? 1 };
    let rows = d.rows.filter((r) => {
      const h = r.houses[0] || {};
      // With a skill entered, hide only what can't be learned yet: a grey recipe still makes money.
      if (f.skill && r.learn && f.skill < r.learn) return false;
      if (!f.all && r.verdict !== "craft" && r.verdict !== "hold") return false;
      if (f.minSold && (h.sold_lo || 0) < f.minSold) return false;
      return true;
    });
    const isHidden = (r) => hidden.has(`${d.profession}:${r.recipe}`);
    const nHidden = rows.filter(isHidden).length;
    if (!showHidden) rows = rows.filter((r) => !isHidden(r));
    const sgn = f.dir === "asc" ? 1 : -1;
    rows.sort((a, b) => {
      if (f.sort === "verdict") return isHidden(a) - isHidden(b) || byVerdict(a, b) * sgn || a.name.localeCompare(b.name);
      const x = sortVal(a), y = sortVal(b);
      return isHidden(a) - isHidden(b) || (typeof x === "string" ? x.localeCompare(y) : x - y) * sgn || a.name.localeCompare(b.name);
    });
    const th = (key, label, title = "") => `<th data-sort="${key}" ${title ? `title="${esc(title)}"` : ""} class="sortable ${f.sort === key ? "sorted " + f.dir : ""}" aria-sort="${f.sort === key ? (f.dir === "asc" ? "ascending" : "descending") : "none"}">${label}</th>`;
    const body = rows.map((r) => {
      const h = r.houses[0] || {};
      const key = `${r.recipe}`;
      const tag = r.on_forever_list ? "" : ` <span class="tag" title="No row on the Forever pattern list${r.origin !== "both" ? `; ${esc(r.origin)}` : ""}">not on list</span>`;
      const off = isHidden(r);
      const hide = ` <button type="button" class="linkish prof-hide" data-hide="${key}" aria-label="${off ? "Unhide" : "Hide"} ${esc(r.name)}" title="${off ? "Put it back in the list" : "Hide this recipe, e.g. if you don't have the pattern"}">${off ? "Unhide" : "Hide"}</button>`;
      return `<tr class="prof-row ${skillClass(r, f.skill)}${off ? " prof-off" : ""}" data-key="${key}" tabindex="0" aria-expanded="${open.has(key)}">
        <td>${hordeItem(items, r.item, `${r.per > 1 ? `<span class="sub-num">makes ${r.per}</span>` : ""}${hide}`)}${tag}</td>
        <td data-label="Materials">${r.cost_ok ? money(r.cost) : `<span class="none" title="Not enough of a material listed on Horde">short</span>`}</td>
        <td data-label="List at">${h.ask ? money(h.ask) : "—"}${h.usual && h.floor > h.usual * 1.05 ? ` <span class="sub-num">buyers paid ${money(h.usual)}</span>` : ""}${h.usual && !h.floor ? ` <span class="sub-num">none listed</span>` : ""}${h.few ? ` <span class="sub-num">few sales</span>` : ""}</td>
        <td data-label="Profit now">${profProfit(h)}</td>
        <td data-label="If it recovers">${h.has_profit && h.dipped ? money(h.recover_profit) : "—"}</td>
        <td data-label="Sold/day">${num(h.sold_lo)}</td>
        <td data-label="Verdict">${profVerdict(r, d)}</td>
      </tr>${open.has(key) ? `<tr class="prof-detail"><td colspan="7">${profDetail(r, d, items)}</td></tr>` : ""}`;
    }).join("");
    const asOf = d.houses.map((h) => `${esc(houseShort(h))} ${ago(h.as_of)}${h.partial ? " (today only)" : ""}`).join(", ");
    // Gear and commodities are separate feeds: with either stalled, verdicts rest on old listings.
    const staleAt = d.houses[0]?.stale_as_of;
    const stale = staleAt && Date.now() / 1000 - staleAt > 2 * 3600 ? `<p class="fine"><strong>Some ${esc(houseShort(d.houses[0]))} prices are from ${ago(staleAt)}, so these verdicts may be out of date.</strong></p>` : "";
    out.innerHTML = `${stale}
      <p class="fine">${count(rows.length)} of ${count(d.rows.length)} recipes. ${f.all ? "" : `Showing those that make ${plain(d.min)}+ a craft now, or would if the price recovers. `}Click one for its materials, sales and break-even.${nHidden ? ` <button type="button" class="linkish" data-show-hidden aria-pressed="${showHidden}">${showHidden ? "Put away" : "Show"} ${count(nHidden)} hidden</button>` : ""}</p>
      <div class="scroll-x"><table class="mini flips prof">
        <thead><tr>${th("name", "Recipe")}${th("cost", "Materials", "One craft's materials, bought through the Horde listings now")}${th("ask", "List at", "The cheapest listing on Horde, at most 10% over what buyers usually pay; what they usually pay when none is listed")}${th("profit", "Profit now", "Per craft, sold at the list price, after the cut")}${th("recover", "If it recovers", "Per craft at what buyers usually pay, when it's listed over 10% under that")}${th("sold", "Sold/d", "Units sold per day on Horde, the tracker's lower bound")}${th("verdict", "Verdict", "Craft: makes your minimum now. Only if you hold: makes it at the usual price")}</tr></thead>
        <tbody>${body || `<tr><td colspan="7">${emptyState("Nothing worth crafting right now", "Lower the minimum profit, or tick Show all.")}</td></tr>`}</tbody>
      </table></div>
      <p class="fine">List at the cheapest price on Horde, but at most 10% over what buyers usually pay, since few pay more; with none listed, at what they usually pay (the median over 24 h, 7 or 14 days). How often a price over 10% under the usual one came back within a day: ${esc(d.recovery.text)} (${esc(d.recovery.from)}); 5 hours was usually too short.</p>
      <p class="fine">Recipes from the WoW Forever client ${esc(d.client_build)} and the Blizzard API; learn skills from the Warcraft Wiki. Data: ${asOf}.</p>`;
  };
  // Each load supersedes the last: a slower earlier response (an older target) is dropped.
  let loadSeq = 0;
  const load = async () => {
    const seq = ++loadSeq;
    out.innerHTML = `<div class="empty-state">Pricing recipes…</div>`;
    const least = store.get(minKey(), null);
    try {
      const res = await api(`/api/professions?prof=${encodeURIComponent(f.prof)}${least === null ? "" : `&min=${Math.round(least * 10000)}`}`);
      if (gen !== profGen || seq !== loadSeq) return;
      d = res;
      const input = $("#prof-form").elements.min;
      if (document.activeElement !== input) input.value = d.min / 10000;
      draw();
    } catch (err) {
      if (gen === profGen && seq === loadSeq && out.isConnected) out.innerHTML = emptyState("Can't price recipes yet", esc(err.message));
    }
  };
  $("#prof-form").addEventListener("submit", (e) => e.preventDefault());
  // Skill and min sold/day apply as you type, and are remembered across loads.
  $("#prof-form").addEventListener("input", (e) => {
    const t = e.target;
    if (t.name !== "skill" && t.name !== "minSold") return;
    f[t.name] = Math.max(0, +t.value || 0);
    store.set(t.name === "skill" ? "profSkill" : "profMinSold", f[t.name]);
    draw();
  });
  $("#prof-form").addEventListener("change", (e) => {
    const t = e.target;
    // Already applied while typing; redrawing as the field loses focus would swallow the click.
    if (t.name === "skill" || t.name === "minSold") return;
    if (t.name === "all") { f.all = t.checked; store.set("profShowAll", f.all); return draw(); }
    // An emptied field goes back to the default.
    if (t.name === "min") store.set(minKey(), t.value === "" ? null : Math.max(0, +t.value || 0));
    if (t.name === "prof") { f.prof = t.value; store.set("profKey", f.prof); }
    load();
  });
  out.addEventListener("click", (e) => {
    const s = e.target.closest("th[data-sort]");
    if (s) {
      const k = s.dataset.sort;
      f.dir = f.sort === k ? (f.dir === "asc" ? "desc" : "asc") : (k === "name" || k === "cost" || k === "verdict" ? "asc" : "desc");
      f.sort = k; store.set("profSortBy", f.sort); store.set("profSortDir", f.dir);
      return draw();
    }
    if (e.target.closest("[data-show-hidden]")) { showHidden = !showHidden; return draw(); }
    const hb = e.target.closest("[data-hide]");
    if (hb) return toggleHidden(hb.dataset.hide);
    if (e.target.closest("a, [data-tip-item], details")) return;
    const tr = e.target.closest("tr.prof-row");
    if (tr) { open.has(tr.dataset.key) ? open.delete(tr.dataset.key) : open.add(tr.dataset.key); draw(); }
  });
  out.addEventListener("keydown", (e) => {
    if (e.target.closest("button")) return;
    const tr = e.target.closest("tr.prof-row");
    if (tr && e.key === "Enter") { open.has(tr.dataset.key) ? open.delete(tr.dataset.key) : open.add(tr.dataset.key); draw(); out.querySelector(`tr[data-key="${tr.dataset.key}"]`)?.focus(); }
  });
  load();
}

function route() {
  hideTip();
  const h = location.hash || "#/";
  const [path, qs] = h.slice(1).split("?");
  const params = new URLSearchParams(qs || "");
  const m = path.match(/^\/item\/(\d+)/);
  const section = path.startsWith("/upgrades") ? "upgrades" : path.startsWith("/professions") ? "professions" : path.startsWith("/status") ? "status" : path.startsWith("/tracker") ? "tracker" : (m || path.startsWith("/browse")) ? "browse" : "advisor";
  document.querySelectorAll("[data-nav]").forEach((a) => a.classList.toggle("active", a.dataset.nav === section));
  $("#hero").classList.toggle("compact", section !== "browse" || !!m);
  $("#layout").classList.toggle("full", section !== "browse");
  if (section !== "advisor") stopLive();
  if (m) return renderItem(m[1], params.get("variant") || "");
  if (section === "status") return renderStatus();
  if (section === "tracker") return renderTracker();
  if (section === "upgrades") return renderUpgrades();
  if (section === "professions") return renderProfessions();
  if (section === "advisor") return renderFlips();
  refreshList();
}

window.addEventListener("hashchange", route);
renderQuality();
loadHouses().then(route).catch((err) => {
  $("#view").innerHTML = `<div class="panel">${emptyState("Can't reach the collector", esc(err.message))}</div>`;
});
setInterval(() => loadHouses().catch(() => {}), 5 * 60 * 1000);
