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
  if bought and bought.price and e.f > 0 and e.f * (1 - cut) - e.d < bought.price then
    -- Under cost: only a new floor (next sync) can change that, so hold to the window's end.
    return "hold", windowEnd, house
  end
  return "sell", nil, house
end

-- AHC.Line is the tooltip text for a decision, or nil. fmt(t) formats a time as "HH:MM".
function AHC.Line(verdict, untilT, house, fmt)
  if not verdict then return nil end
  local text
  if verdict == "sell" then
    text = "AHC: Sell"
  elseif untilT then
    text = "AHC: Hold until " .. fmt(untilT)
  else
    text = "AHC: Hold"
  end
  if house == 116 then text = text .. " on Blackwater" end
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
