-- AHC deals: which live listings are worth flipping now. Pure: no WoW API, so it runs under plain
-- Lua in tests. The NUC sets every limit (data.deals); this only compares prices with them.
AHC = AHC or {}

local STALE = 6 * 3600
local HOUSES = {[113] = "Horde", [116] = "Blackwater"}

-- take fills from listings (cheapest first) up to cap units priced at most maxUnit; returns the
-- units, the dearest price taken and how many of each listing were taken.
local function take(ls, cap, maxUnit)
  local units, price, taken = 0, 0, {}
  for i, l in ipairs(ls) do
    if units >= cap or l.unit > maxUnit then break end
    local n = math.min(l.count, cap - units)
    units, price, taken[i] = units + n, l.unit, n
  end
  return units, price, taken
end

-- judge one item's live listings against its limit. For a relist the live listings also compete
-- with the resale: units near it beyond what the NUC allowed for (c) shrink the cap, and a cheaper
-- one lowers the resale, and so the net per unit, by the difference after the cut.
local function judge(id, d, lim, house, ls, cut)
  local live = {}
  for _, l in ipairs(ls) do
    if l.unit and l.count and l.unit > 0 and l.count > 0 then live[#live + 1] = l end
  end
  table.sort(live, function(a, b) return a.unit < b.unit end)
  local cap, sell, net = lim.n, lim.s, lim.e
  local units, price, taken = take(live, cap, lim.u)
  if lim.h == house then
    -- What isn't taken competes with the resale, and taking less leaves more of it: repeat until
    -- the purchase settles (each pass takes no more than the last, so it always does).
    while true do
      local near, cheapest = 0, nil
      for i, l in ipairs(live) do
        local left = l.count - (taken[i] or 0)
        if left > 0 then
          if l.unit <= 1.1 * lim.s then near = near + left end
          if not cheapest then cheapest = l.unit end
        end
      end
      cap, sell, net = lim.n, lim.s, lim.e
      local extra = near - (lim.c or 0)
      if extra > 0 then cap = cap - extra end
      if cheapest and cheapest - 1 < sell then
        sell = cheapest - 1
        net = lim.e - math.floor((lim.s - sell) * (1 - cut) + 0.5)
      end
      if cap < 1 or net < 1 then return nil end
      -- A lower resale lowers the limit in proportion, so it keeps the NUC's minimum return.
      local maxUnit = math.min(lim.u, net - 1, math.floor(lim.u * net / lim.e))
      local u2, p2, t2 = take(live, cap, maxUnit)
      local settled = u2 == units
      units, price, taken = u2, p2, t2
      if settled or units == 0 then break end
    end
  end
  if units == 0 then return nil end
  local profit = 0
  for i, l in ipairs(live) do
    if taken[i] then profit = profit + taken[i] * (net - l.unit) end
  end
  return {id = id, name = d.nm, units = units, price = price, limit = lim.u, sell = sell, sellHouse = lim.h,
    play = lim.p, profit = profit}
end

-- AHC.FindDeals takes listings = {[itemID] = {{unit = copper per unit, count = units}, ...}} seen on
-- house, and returns the deals sorted by profit, most first: {id, name, units, price (the dearest
-- unit taken), limit, sell, sellHouse, play, profit}.
function AHC.FindDeals(data, house, listings, now)
  local rows = {}
  if type(data) ~= "table" or type(data.deals) ~= "table" or not house or not data.generated
    or now - data.generated > STALE then
    return rows
  end
  local floor = data.minprofit or 0
  for id, ls in pairs(listings or {}) do
    local d = data.deals[id]
    local lim = d and d.b and d.b[house]
    if lim then
      local r = judge(id, d, lim, house, ls, data.cut and data.cut[lim.h] or 0)
      if r and r.profit >= floor then rows[#rows + 1] = r end
    end
  end
  table.sort(rows, function(a, b)
    if a.profit ~= b.profit then return a.profit > b.profit end
    return a.id < b.id
  end)
  return rows
end

-- AHC.Judge judges what one auction house visit has shown: visit.exact = {[itemID] = listings} from
-- item searches (every listing), visit.browse = {[itemID] = {min = cheapest, qty = total units}} from
-- browsing (Auctionator's full scan). Exact listings win; a browse-only item under its limit is a
-- lead (lead = true), its profit an upper bound: as if every unit up to the cap were the cheapest.
function AHC.Judge(data, house, visit, now)
  local exact = visit and visit.exact or {}
  local rows = AHC.FindDeals(data, house, exact, now)
  if #rows == 0 and (type(data) ~= "table" or type(data.deals) ~= "table" or not house or not data.generated
    or now - data.generated > STALE) then
    return rows
  end
  local floor = data.minprofit or 0
  for id, b in pairs(visit and visit.browse or {}) do
    local d = data.deals[id]
    local lim = d and d.b and d.b[house]
    if lim and exact[id] == nil and b.min and b.min > 0 and b.min <= lim.u and (b.qty or 0) > 0 then
      -- The NUC's resale stands: the cheapest live listing is usually the bargain itself, and the
      -- rest of the ladder shows once the item is opened.
      local profit = math.min(lim.n, b.qty) * (lim.e - b.min)
      if profit >= floor then
        rows[#rows + 1] = {id = id, name = d.nm, lead = true, price = b.min, limit = lim.u, sell = lim.s,
          sellHouse = lim.h, play = lim.p, profit = profit}
      end
    end
  end
  -- A ledge and a deal on the same item buy the same units: keep the better one.
  local at = {}
  for i, r in ipairs(rows) do at[r.id] = i end
  for id, ls in pairs(AHC.FindLedge and exact or {}) do
    local l = AHC.FindLedge(data, house, id, ls, now)
    if l and not at[id] then
      rows[#rows + 1] = l
    elseif l and l.profit > rows[at[id]].profit then
      rows[at[id]] = l
    end
  end
  table.sort(rows, function(a, b)
    if a.profit ~= b.profit then return a.profit > b.profit end
    return a.id < b.id
  end)
  return rows
end

-- AHC.Money: 12050 -> "1g20s", 10000 -> "1g", 4550 -> "45s50c", 12 -> "12c".
function AHC.Money(c)
  c = math.floor(c + 0.5)
  local g, s, cc = math.floor(c / 10000), math.floor(c / 100) % 100, c % 100
  if g > 0 then
    return s > 0 and ("%dg%02ds"):format(g, s) or ("%dg"):format(g)
  elseif s > 0 then
    return cc > 0 and ("%ds%02dc"):format(s, cc) or ("%ds"):format(s)
  end
  return ("%dc"):format(cc)
end

-- AHC.DealLine: "Thunderwood ×40 at 1g20s (limit 1g45s), resell ~1g80s on Horde, hold  +38g", or for a
-- lead "Thunderwood from 1g20s (limit 1g45s), resell ~1g80s on Horde, hold  up to +38g".
function AHC.DealLine(r)
  local play = (r.play or ""):gsub("_", " ")
  if r.ledge then
    return ("%s: buy all %d up to %s (%s), relist at %s on %s  +%s"):format(r.name or ("item " .. tostring(r.id)), r.units,
      AHC.Money(r.price), AHC.Money(r.cost), AHC.Money(r.sell), HOUSES[r.sellHouse] or tostring(r.sellHouse), AHC.Money(r.profit))
  end
  if r.lead then
    return ("%s from %s (limit %s), resell ~%s on %s, %s  up to +%s"):format(r.name or ("item " .. tostring(r.id)),
      AHC.Money(r.price), AHC.Money(r.limit), AHC.Money(r.sell), HOUSES[r.sellHouse] or tostring(r.sellHouse), play,
      AHC.Money(r.profit))
  end
  return ("%s ×%d at %s (limit %s), resell ~%s on %s, %s  +%s"):format(r.name or ("item " .. tostring(r.id)), r.units,
    AHC.Money(r.price), AHC.Money(r.limit), AHC.Money(r.sell), HOUSES[r.sellHouse] or tostring(r.sellHouse), play,
    AHC.Money(r.profit))
end
