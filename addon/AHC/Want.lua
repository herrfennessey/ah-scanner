-- AHC wants: what you still need for your Tracker lists (data.wants, from the NUC) against the live
-- prices. Pure: no WoW API, so it runs under plain Lua in tests. The NUC sets the most to pay (the
-- usual price, from its hourly scans); this only compares what the auction house shows with it.
AHC = AHC or {}

local STALE = 6 * 3600
local ORDER = {buy = 1, wait = 2, unknown = 3, unseen = 4}

local function fresh(data, now)
  return type(data) == "table" and type(data.wants) == "table" and data.generated and now - data.generated <= STALE
end

-- remaining: units still to buy. Ones in your bags or bank count before you've ticked them.
local function remaining(id, w, held)
  return math.max(0, math.min(w.l, w.n - (held and held(id) or 0)))
end

-- judge says what to do about one item: state "buy" (units at or under the limit, price the dearest
-- of them; lead when only the cheapest price is known), "wait" (price = cheapest), "unknown" (the NUC
-- has no usual price for it) or "unseen" (not in what you've read).
local function judge(id, w, left, visit)
  local r = {want = true, id = id, name = w.nm, list = w.f, left = left, limit = w.u, state = "unseen"}
  local ls, b = visit.exact and visit.exact[id], visit.browse and visit.browse[id]
  if ls then
    local live = {}
    for _, l in ipairs(ls) do
      if (l.unit or 0) > 0 and (l.count or 0) > 0 and not l.own then live[#live + 1] = l end
    end
    table.sort(live, function(x, y) return x.unit < y.unit end)
    if not live[1] then return r end
    local units, price = 0, live[1].unit
    for _, l in ipairs(live) do
      if units >= left or l.unit > w.u then break end
      units, price = units + math.min(l.count, left - units), l.unit
    end
    r.price = price
    if units > 0 then r.units, r.state = units, "buy" else r.state = "wait" end
  elseif b and (b.min or 0) > 0 and (b.qty or 0) > 0 then
    r.price = b.min
    if b.min > w.u then
      r.state = "wait"
    else
      r.state = "buy"
      if left == 1 then r.units = 1 else r.lead = true end
    end
  end
  if w.u <= 0 and r.price then r.state = "unknown" end
  return r
end

-- AHC.FindWants lists what you still need, what to buy now first, then the nearest to its limit.
-- held(id): how many you carry (optional).
function AHC.FindWants(data, visit, now, held)
  local rows = {}
  if not fresh(data, now) then return rows end
  for id, w in pairs(data.wants) do
    local left = remaining(id, w, held)
    if left > 0 then rows[#rows + 1] = judge(id, w, left, visit or {}) end
  end
  local function over(r) return r.price and r.limit > 0 and r.price / r.limit or 0 end
  table.sort(rows, function(a, b)
    if a.state ~= b.state then return ORDER[a.state] < ORDER[b.state] end
    if over(a) ~= over(b) then return over(a) < over(b) end
    if a.name ~= b.name then return a.name < b.name end
    return a.id < b.id
  end)
  return rows
end

-- AHC.Buyable counts the rows to buy now.
function AHC.Buyable(wants)
  local n = 0
  for _, r in ipairs(wants or {}) do
    if r.state == "buy" then n = n + 1 end
  end
  return n
end

-- AHC.WantNames: the names of what you still need, sorted, for Auctionator's shopping list.
function AHC.WantNames(data, held)
  local names = {}
  for id, w in pairs(type(data) == "table" and data.wants or {}) do
    if remaining(id, w, held) > 0 then names[#names + 1] = w.nm end
  end
  table.sort(names)
  return names
end

-- AHC.WantLine: the tooltip line, "AHC: Need 1 for Beasts Deck, buy up to 13g", or nil.
function AHC.WantLine(data, id, now, held)
  if not fresh(data, now) then return nil end
  local w = data.wants[id]
  local left = w and remaining(id, w, held) or 0
  if left == 0 then return nil end
  local s = ("AHC: Need %d for %s"):format(left, w.f)
  return w.u > 0 and ("%s, buy up to %s"):format(s, AHC.Money(w.u)) or s
end

-- AHC.WantRow: one line for the small window: "Buy Ace of Beasts at 10g (up to 13g), for Beasts Deck".
function AHC.WantRow(r)
  local n = r.units and r.left > 1 and (" ×%d"):format(r.units) or ""
  return ("Buy %s%s %s %s (up to %s), for %s"):format(r.name, n, r.lead and "from" or "at", AHC.Money(r.price),
    AHC.Money(r.limit), r.list)
end
