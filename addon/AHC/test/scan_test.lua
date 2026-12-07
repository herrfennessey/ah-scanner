-- Scan.lua against stubbed WoW globals: lua addon/AHC/test/scan_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

-- WoW stubs.
local frames = {}
CreateFrame = function()
  local f = {events = {}}
  function f:RegisterEvent(e) self.events[e] = true end
  function f:SetScript(_, fn) self.onEvent = fn end
  frames[#frames + 1] = f
  return f
end
local function fire(event, ...)
  for _, f in ipairs(frames) do
    if f.events[event] and f.onEvent then f.onEvent(f, event, ...) end
  end
end
local queue = {}
C_Timer = {After = function(_, fn) queue[#queue + 1] = fn end}
local function runOne()
  local fn = table.remove(queue, 1)
  if fn then fn() end
  return fn ~= nil
end
local function runAll() while runOne() do end end
hooksecurefunc = function(a, b, c)
  if type(a) == "string" then
    local orig = _G[a]
    _G[a] = function(...) orig(...); b(...) end
  else
    local orig = a[b]
    a[b] = function(...) orig(...); c(...) end
  end
end
QueryAuctionItems = function() end
local rows, reads = {}, 0
GetNumAuctionItems = function() return #rows, #rows end
-- name, texture, count, quality, canUse, level, levelColHeader, minBid, minIncrement, buyout,
-- bidAmount, highBidder, bidderFullName, owner, ownerFullName, saleStatus, itemId, hasAllInfo
GetAuctionItemInfo = function(_, i)
  reads = reads + 1
  local r = rows[i]
  return "x", 0, r.count, 1, true, 1, "", 0, 0, r.buyout, 0, nil, nil, "Seller", nil, 0, r.id, true
end
local faction, subzone = nil, "Booty Bay"
UnitFactionGroup = function() return faction end
GetSubZoneText = function() return subzone end
SlashCmdList = {}
time = os.time
print = print

local now = os.time()
AHC_DATA = {v = 2, generated = now, start = now, cut = {}, items = {}, minprofit = 0,
  deals = {[7] = {nm = "Widget", b = {[113] = {u = 1000, n = 1000, s = 1500, h = 113, e = 1400, p = "hold"},
    [116] = {u = 1000, n = 1000, s = 1500, h = 113, e = 1400, p = "hold"}}}}}

dofile(dir .. "/Deals.lua")
dofile(dir .. "/Scan.lua")

-- House detection.
eq("Horde auctioneer", AHC.DetectHouse("Horde", "Orgrimmar"), 113)
eq("Booty Bay", AHC.DetectHouse(nil, "Booty Bay"), 116)
eq("unknown neutral", AHC.DetectHouse(nil, "Gadgetzan"), nil)
eq("override", AHC.DetectHouse(nil, "Gadgetzan", "blackwater"), 116)
eq("override horde", AHC.DetectHouse(nil, "Booty Bay", "horde"), 113)

fire("AUCTION_HOUSE_SHOW")
eq("visit house", AHC.Visit.house, 116)

-- A getAll of 1200 rows is read 500 a frame.
for i = 1, 1200 do rows[i] = {id = 7, count = 1, buyout = 500} end
local got, calls = nil, 0
local function done(r) got, calls = r, calls + 1 end
QueryAuctionItems("", nil, nil, 0, nil, nil, true)
AHC.ReadList(done)
eq("first frame reads 500", reads, 500)
eq("not done after one frame", calls, 0)
runAll()
eq("all rows read", reads, 1200)
eq("done once", calls, 1)
eq("one deal", got and #got, 1)
eq("all units", got and got[1] and got[1].units, 1000) -- capped at n

local function units(id)
  local n = 0
  for _, l in ipairs(AHC.Visit.listings[id] or {}) do n = n + l.count end
  return n
end

-- The same item searched twice: the second search replaces the first.
rows = {{id = 7, count = 20, buyout = 20 * 500}}
QueryAuctionItems("Widget", nil, nil, 0)
AHC.ReadList(done); runAll()
eq("first search", units(7), 20)
rows = {{id = 7, count = 5, buyout = 5 * 500}}
QueryAuctionItems("Widget", nil, nil, 0)
AHC.ReadList(done); runAll()
eq("second search replaces", units(7), 5)

-- The same page read again (the event fires more than once) doesn't double; a next page adds.
AHC.ReadList(done); runAll()
eq("same page again", units(7), 5)
rows = {{id = 7, count = 3, buyout = 3 * 500}}
QueryAuctionItems("Widget", nil, nil, 1)
AHC.ReadList(done); runAll()
eq("next page adds", units(7), 8)
eq("per-unit price", AHC.Visit.listings[7][1].unit, 500)

-- Final review: listings bought or gone drop out. The same page read again without the item
-- empties it; a new exact search by its name that finds nothing empties it too.
rows = {{id = 7, count = 6, buyout = 6 * 500}, {id = 8, count = 1, buyout = 100}}
QueryAuctionItems("", nil, nil, 0)
AHC.ReadList(done); runAll()
eq("before buying", units(7), 6)
rows = {{id = 8, count = 1, buyout = 100}}
AHC.ReadList(done); runAll()
eq("bought out: gone from the same page", units(7), 0)
rows = {{id = 7, count = 6, buyout = 6 * 500}}
QueryAuctionItems("", nil, nil, 0)
AHC.ReadList(done); runAll()
rows = {}
QueryAuctionItems("widget", nil, nil, 0, nil, nil, false, true)
AHC.ReadList(done); runAll()
eq("searched by name, none left", units(7), 0)

-- Bid-only listings are kept with unit 0 (FindDeals skips them); the event reads the list.
rows = {{id = 7, count = 4, buyout = 0}}
QueryAuctionItems("Widget", nil, nil, 0)
local before = calls
AHC.OnDeals = done
fire("AUCTION_ITEM_LIST_UPDATE"); runAll()
eq("event reads the list", calls, before + 1)
eq("bid only unit 0", AHC.Visit.listings[7][1].unit, 0)

-- /ahc house overrides; closing the AH clears the visit and the override.
faction, subzone = nil, "Gadgetzan"
fire("AUCTION_HOUSE_SHOW")
eq("Gadgetzan unknown", AHC.Visit.house, nil)
SlashCmdList.AHC("house blackwater")
eq("override sets the house", AHC.Visit.house, 116)
fire("AUCTION_HOUSE_CLOSED")
eq("closed clears listings", next(AHC.Visit.listings), nil)
fire("AUCTION_HOUSE_SHOW")
eq("override cleared on close", AHC.Visit.house, nil)

if failures > 0 then
  print(failures .. " failed"); os.exit(1)
end
print("ok")
