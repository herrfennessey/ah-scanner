-- AHC: the sell/hold decision. Pure: no WoW API, so it runs under plain Lua in tests.
-- All modelling happens on the NUC; this only compares its numbers with what you paid and the clock.
AHC = AHC or {}

local HOUR = 3600
local STALE = 6 * HOUR

-- nextSell returns the start of the first 'S' hour after hour index i, or nil.
local function nextSell(s, start, i)
  for j = i + 2, #s do
    if s:sub(j, j) == "S" then
      return start + (j - 1) * HOUR
    end
  end
  return nil
end

-- AHC.Decide returns "sell" | "hold" | nil, the time to hold until (or nil), and the house.
-- bought = {price = copper per unit, time = unix} from Journalator, or nil.
function AHC.Decide(data, itemID, now, bought)
  if type(data) ~= "table" or type(data.items) ~= "table" then return nil end
  local item = data.items[itemID]
  if not item or not data.generated or now - data.generated > STALE then return nil end
  local house = item.best
  local e = item.h and item.h[house]
  if not e or type(e.s) ~= "string" then return nil end
  local i = math.floor((now - data.start) / HOUR) -- 0-based hour index
  if i < 0 or i >= #e.s then return nil end

  if bought and bought.time and now - bought.time > e.w then
    return "sell", nil, house
  end
  local windowEnd = bought and bought.time and (bought.time + e.w)
  if e.s:sub(i + 1, i + 1) == "H" then
    -- Never promise a time past the window: the line turns to Sell then.
    local untilT = nextSell(e.s, data.start, i)
    if windowEnd and (not untilT or windowEnd < untilT) then untilT = windowEnd end
    return "hold", untilT, house
  end
  local cut = (data.cut and data.cut[house]) or 0
  -- Judged at the price the line says to list at, which can be well under the cheapest listing.
  local price = AHC.Price(data, itemID, now, house)
  local listAt = price and price.p or e.f
  if bought and bought.price and listAt > 0 and listAt * (1 - cut) - e.d < bought.price then
    -- Under cost: only new prices (next sync) can change that, so hold to the window's end.
    return "hold", windowEnd, house
  end
  return "sell", nil, house
end

-- AHC.Price returns what to list an item at on a house and that house, or nil. With no house given:
-- Horde if it's priced there, else Blackwater. The entry is {p = list price, c = cheapest listing,
-- u = what buyers usually pay, f = 1 when that's only a purchase or two, v = what a vendor pays when
-- that beats the list price after the cut}, worked out on the NUC.
function AHC.Price(data, itemID, now, house)
  if type(data) ~= "table" or type(data.prices) ~= "table" then return nil end
  if not data.generated or now - data.generated > STALE then return nil end
  local byHouse = data.prices[itemID]
  if type(byHouse) ~= "table" then return nil end
  house = house or (byHouse[113] and 113) or 116
  local e = byHouse[house]
  if type(e) ~= "table" or not e.p then return nil end
  return e, house
end

-- priceReason says where a list price comes from.
local function priceReason(e)
  local text
  if not e.c then
    text = "none listed; buyers usually pay this"
  elseif not e.u then
    text = "cheapest now; no recent sales"
  elseif e.c > e.p then
    text = ("cheapest is %s, but buyers pay %s"):format(AHC.Money(e.c), AHC.Money(e.u))
  elseif e.c < 0.9 * e.u then
    text = "cheapest now; buyers usually pay " .. AHC.Money(e.u)
  else
    text = "cheapest now"
  end
  if e.f then text = text .. ", few sales" end
  return " (" .. text .. ")"
end

-- AHC.Line is the tooltip text for a decision and a list price (AHC.Price's entry), either of them
-- nil when unknown, or nil without both. fmt(t) formats a time as "HH:MM".
function AHC.Line(verdict, untilT, house, fmt, price)
  if price and price.v and verdict ~= "hold" then
    return ("AHC: Vendor it for %s (list price only %s)"):format(AHC.Money(price.v), AHC.Money(price.p))
  end
  if not verdict then
    if not price then return nil end
    return "AHC: List at " .. AHC.Money(price.p) .. (house == 116 and " on Blackwater" or "") .. priceReason(price)
  end
  local text
  if verdict == "sell" then
    text = "AHC: Sell"
  elseif untilT then
    text = "AHC: Hold until " .. fmt(untilT)
  else
    text = "AHC: Hold"
  end
  if house == 116 then text = text .. " on Blackwater" end
  if price and verdict == "sell" then
    text = text .. ", list at " .. AHC.Money(price.p) .. priceReason(price)
  elseif price then
    text = text .. " (list price now " .. AHC.Money(price.p) .. ")"
  end
  return text
end

-- AHC.CraftLine is the tooltip text saying whether now is a cheap moment to buy every material for
-- a batch of the product itemID (judged on the NUC against the batch's 3-day median), or nil.
function AHC.CraftLine(data, itemID, now)
  if type(data) ~= "table" or type(data.crafts) ~= "table" then return nil end
  if not data.generated or now - data.generated > STALE then return nil end
  local c = data.crafts[itemID]
  if type(c) ~= "table" then return nil end
  local pct = math.floor(math.abs(c.p or 0) * 100 + 0.5)
  if c.st == "craft" then
    if pct == 0 then return "AHC: Craft now (at the 3-day median)" end
    return ("AHC: Craft now (%d%% under 3-day median)"):format(pct)
  elseif c.st == "wait" then
    if pct == 0 then return "AHC: Wait to craft (just over 3-day median)" end
    return ("AHC: Wait to craft (%d%% over 3-day median)"):format(pct)
  elseif c.st == "noprofit" then
    return "AHC: Cheap to craft, no profit"
  end
  return nil
end
