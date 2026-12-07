-- AHC deals: which live listings are worth flipping now. Pure: no WoW API, so it runs under plain
-- Lua in tests. The NUC sets every limit (data.deals); this only compares prices with them.
AHC = AHC or {}

local STALE = 6 * 3600
local HOUSES = {[113] = "Horde", [116] = "Blackwater"}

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
      local cheap = {}
      for _, l in ipairs(ls) do
        if l.unit and l.count and l.unit > 0 and l.count > 0 and l.unit <= lim.u then
          cheap[#cheap + 1] = l
        end
      end
      table.sort(cheap, function(a, b) return a.unit < b.unit end)
      local units, profit, price = 0, 0, 0
      for _, l in ipairs(cheap) do
        if units >= lim.n then break end
        local take = math.min(l.count, lim.n - units)
        units = units + take
        profit = profit + take * (lim.e - l.unit)
        price = l.unit
      end
      if units > 0 and profit >= floor then
        rows[#rows + 1] = {id = id, name = d.nm, units = units, price = price, limit = lim.u, sell = lim.s,
          sellHouse = lim.h, play = lim.p, profit = profit}
      end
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

-- AHC.DealLine: "Thunderwood ×40 at 1g20s (limit 1g45s), resell ~1g80s on Horde, hold  +38g".
function AHC.DealLine(r)
  local play = (r.play or ""):gsub("_", " ")
  return ("%s ×%d at %s (limit %s), resell ~%s on %s, %s  +%s"):format(r.name or ("item " .. tostring(r.id)), r.units,
    AHC.Money(r.price), AHC.Money(r.limit), AHC.Money(r.sell), HOUSES[r.sellHouse] or tostring(r.sellHouse), play,
    AHC.Money(r.profit))
end
