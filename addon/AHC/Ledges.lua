-- AHC ledges: units dumped under a thick shelf of listings at the item's usual price. Buy them all and
-- relist at the shelf's price. Pure: no WoW API. The rule is the NUC's (PlanResets in
-- internal/report/resets.go), run on the live order book, with its limits from data.ledgerule.
AHC = AHC or {}

local STALE = 6 * 3600
local FRESH = 15 * 60 -- a ledge read longer ago than this has probably been bought

-- limits returns the ledge limits of one item and the rule, or nil.
local function limits(data, house, id, now)
  if type(data) ~= "table" or type(data.ledges) ~= "table" or type(data.ledgerule) ~= "table" then return nil end
  if data.ledgerule.house ~= house or not data.generated or now - data.generated > STALE then return nil end
  return data.ledges[id], data.ledgerule, data.cut and data.cut[house] or 0
end

-- paid is how many units buyers took lately at a shelf price or more (see AddonLedge.Paid in
-- internal/report/ledges.go): v = {upto1, units1, upto2, units2, ...}, dearest first.
local function paid(v, shelf)
  local units = 0
  for i = 1, #v - 1, 2 do
    if shelf > v[i] then break end
    units = v[i + 1]
  end
  return units
end

-- layers adds listings up per price, cheapest first: {{unit, count, own}, ...}.
local function layers(ls)
  local by, out = {}, {}
  for _, l in ipairs(ls) do
    if (l.unit or 0) > 0 and (l.count or 0) > 0 then
      local x = by[l.unit]
      if not x then
        x = {unit = l.unit, count = 0}
        by[l.unit], out[#out + 1] = x, x
      end
      x.count = x.count + l.count
      x.own = x.own or l.own
    end
  end
  table.sort(out, function(a, b) return a.unit < b.unit end)
  return out
end

-- AHC.FindLedge judges one item's live listings (see AHC.FindDeals) and returns a row like its rows,
-- with ledge = true, cost and gone (when it's too old to show), or nil.
function AHC.FindLedge(data, house, id, ls, now)
  local lim, rule, cut = limits(data, house, id, now)
  if not lim or not lim.v or not rule.clear or (ls.at and now - ls.at > FRESH) then return nil end
  local book = layers(ls)
  local units, cost, best = 0, 0, nil
  for k = 1, #book - 1 do
    -- Your own listing can't be bought, and left there it undercuts the relist.
    if book[k].own then break end
    units = units + book[k].count
    cost = cost + book[k].unit * book[k].count
    -- More than buyers took lately at any price can't sell out in time.
    if cost > rule.cost or units * 12 > lim.n * rule.clear then break end
    local at = book[k + 1].unit
    if at > lim.t then break end
    local profit = math.floor(units * (at * (1 - cut) - lim.d) + 0.5) - cost
    if profit >= rule.profit and profit >= rule.roi * cost and at >= rule.gap * book[k].unit
      and (not best or profit > best.profit) then
      local shelf = 0
      for j = k + 1, #book do
        if book[j].unit > rule.band * at then break end
        shelf = shelf + book[j].count
      end
      -- All of it sells out in rule.clear hours at the pace buyers paid the shelf price or more.
      local took = paid(lim.v, at)
      if shelf >= units and units * 12 <= took * rule.clear then
        best = {id = id, name = lim.nm, ledge = true, units = units, price = book[k].unit, limit = book[k].unit,
          hours = math.ceil(units * 12 / took),
          cost = cost, sell = at, sellHouse = house, play = "ledge", profit = profit,
          gone = ls.at and ls.at + FRESH + 1}
      end
    end
  end
  return best
end

-- AHC.LedgeBound is the most a ledge on an item could make, going by a browse's cheapest price and
-- total units, or nil when it can't be one: at least half the units must be shelf.
function AHC.LedgeBound(data, house, id, min, qty, now)
  local lim, rule, cut = limits(data, house, id, now)
  if not lim or (min or 0) <= 0 then return nil end
  local net = lim.t * (1 - cut) - lim.d
  if net < (1 + rule.roi) * min or lim.t < rule.gap * min then return nil end
  if not lim.v or not rule.clear then return nil end
  local units = math.floor(math.min(lim.n * rule.clear / 12, (qty or 0) / 2, rule.cost / min))
  local bound = units * (net - min)
  return bound >= rule.profit and bound or nil
end

-- AHC.LadderCut says whether a partly loaded order book may hide the shelf: everything read so far is
-- within its reach.
function AHC.LadderCut(data, house, id, ls, now)
  local lim, rule = limits(data, house, id, now)
  if not lim then return false end
  local dearest = 0
  for _, l in ipairs(ls) do dearest = math.max(dearest, l.unit or 0) end
  return dearest > 0 and dearest <= rule.band * lim.t
end

-- AHC.ToOpen lists the browsed items worth opening, as {id, ...}: the deal leads and the possible
-- ledges in turn, each most profit first, at most max. Before them, what your Tracker lists need
-- several of and looks cheap: a browse shows only the cheapest unit.
function AHC.ToOpen(data, house, visit, now, max)
  local leads, ledges = {}, {}
  for _, r in ipairs(AHC.Judge(data, house, visit, now)) do
    if r.lead then leads[#leads + 1] = r.id end
  end
  for id, b in pairs(visit.browse) do
    local p = visit.exact[id] == nil and AHC.LedgeBound(data, house, id, b.min, b.qty, now)
    if p then ledges[#ledges + 1] = {id = id, p = p} end
  end
  table.sort(ledges, function(a, b)
    if a.p ~= b.p then return a.p > b.p end
    return a.id < b.id
  end)
  local out, seen = {}, {}
  local function add(id)
    if id and not seen[id] and #out < max then seen[id], out[#out + 1] = true, id end
  end
  for _, r in ipairs(AHC.FindWants and AHC.FindWants(data, visit, now, AHC.Held) or {}) do
    if r.lead then add(r.id) end
  end
  for i = 1, math.max(#leads, #ledges) do
    add(ledges[i] and ledges[i].id)
    add(leads[i])
  end
  return out
end
