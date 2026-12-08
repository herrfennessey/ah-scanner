-- Scan.lua against a stubbed modern auction house (C_AuctionHouse, as on WoW Forever):
-- lua addon/AHC/test/scan_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
local failures = 0
local out = print
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    out(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

-- The client throws on events it doesn't know, like the real one ("Attempt to register unknown event").
local known = {}
for _, e in ipairs({"AUCTION_HOUSE_SHOW", "AUCTION_HOUSE_CLOSED", "AUCTION_HOUSE_BROWSE_RESULTS_UPDATED",
  "AUCTION_HOUSE_BROWSE_RESULTS_ADDED", "COMMODITY_SEARCH_RESULTS_UPDATED", "COMMODITY_SEARCH_RESULTS_ADDED",
  "ITEM_SEARCH_RESULTS_UPDATED", "ITEM_SEARCH_RESULTS_ADDED", "PLAYER_LOGIN"}) do
  known[e] = true
end
local frames = {}
CreateFrame = function()
  local f = {events = {}}
  function f:RegisterEvent(e)
    if not known[e] then error("Attempt to register unknown event \"" .. e .. "\"") end
    self.events[e] = true
  end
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
local function runAll()
  while #queue > 0 do table.remove(queue, 1)() end
end

local browse, commodity, items = {}, {}, {}
C_AuctionHouse = {
  GetBrowseResults = function() return browse end,
  GetNumCommoditySearchResults = function(id) return #(commodity[id] or {}) end,
  GetCommoditySearchResultInfo = function(id, i) return commodity[id][i] end,
  GetNumItemSearchResults = function(key) return #(items[key.itemID] or {}) end,
  GetItemSearchResultInfo = function(key, i) return items[key.itemID][i] end,
}
local faction, subzone = "Horde", "Undercity"
UnitFactionGroup = function() return faction end
GetSubZoneText = function() return subzone end
SlashCmdList = {}
local clock = os.time()
time = function() return clock end

local now = clock
AHC_DATA = {v = 2, generated = now, start = now, cut = {[113] = 0.05}, items = {}, minprofit = 0,
  deals = {
    [7] = {nm = "Widget", b = {[113] = {u = 1000, n = 1000, s = 1500, h = 116, e = 1400, c = 0, p = "hold"}}},
    [9] = {nm = "Sword", b = {[113] = {u = 50000, n = 2, s = 90000, h = 116, e = 70000, c = 0, p = "hold"}}},
  }}

dofile(dir .. "/Deals.lua")
local ok, err = pcall(dofile, dir .. "/Scan.lua")
eq("loads on the modern client", ok, true)
if not ok then out(err) end

local got, calls, info = nil, 0, nil
AHC.OnDeals = function(r, i) got, calls, info = r, calls + 1, i end
local printed = {}
print = function(s) printed[#printed + 1] = s end

-- House detection.
eq("Horde auctioneer", AHC.DetectHouse("Horde", "Orgrimmar"), 113)
eq("Booty Bay", AHC.DetectHouse(nil, "Booty Bay"), 116)
eq("unknown neutral", AHC.DetectHouse(nil, "Gadgetzan"), nil)
eq("override", AHC.DetectHouse(nil, "Gadgetzan", "blackwater"), 116)

fire("AUCTION_HOUSE_SHOW")
eq("Undercity is Horde", AHC.Visit.house, 113)

-- A browse (Auctionator's full scan): cheapest price and total per item, a lead. Several events
-- in a row are judged once.
browse = {{itemKey = {itemID = 7}, minPrice = 500, totalQuantity = 100}}
fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
fire("AUCTION_HOUSE_BROWSE_RESULTS_ADDED", {{itemKey = {itemID = 8}, minPrice = 1, totalQuantity = 1}})
eq("judged later", calls, 0)
runAll()
eq("judged once", calls, 1)
eq("one lead", got and #got, 1)
eq("lead", got and got[1] and got[1].lead, true)
eq("browse added kept", AHC.Visit.browse[8] and AHC.Visit.browse[8].min, 1)
eq("items read", info and info.read, 2)

-- /ahc alone: a status line.
SlashCmdList.AHC("")
eq("status", printed[#printed], "AHC: Horde, data 0 min old, limits for 2 items; read 2 items, 1 bargains")

-- Opening the item: every listing, an exact deal.
commodity[7] = {{unitPrice = 500, quantity = 30}, {unitPrice = 900, quantity = 10}, {unitPrice = 1200, quantity = 99}}
fire("COMMODITY_SEARCH_RESULTS_UPDATED", 7)
runAll()
eq("exact", got and got[1] and got[1].lead, nil)
eq("exact units", got and got[1] and got[1].units, 40)

-- More results of the same search add up; a fresh search replaces.
commodity[7] = {{unitPrice = 500, quantity = 30}, {unitPrice = 900, quantity = 10}, {unitPrice = 950, quantity = 5}}
fire("COMMODITY_SEARCH_RESULTS_ADDED", 7)
runAll()
eq("added results", got and got[1] and got[1].units, 45)

-- Bought out: the search comes back empty and the deal goes.
commodity[7] = {}
fire("COMMODITY_SEARCH_RESULTS_UPDATED", 7)
runAll()
eq("gone", got and #got, 0)

-- A browse after that is newer news about the item: a lead again.
browse = {{itemKey = {itemID = 7}, minPrice = 600, totalQuantity = 10}}
fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
runAll()
eq("newer browse", got and got[1] and got[1].lead, true)
browse = {{itemKey = {itemID = 7}, minPrice = 0, totalQuantity = 0}}
fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
runAll()
eq("browse none left", got and #got, 0)

-- Gear: item search results carry the buyout for the auction.
items[9] = {{buyoutAmount = 40000, quantity = 1}, {buyoutAmount = 0, quantity = 1}}
fire("ITEM_SEARCH_RESULTS_UPDATED", {itemID = 9})
runAll()
eq("gear deal", got and got[1] and got[1].id, 9)
eq("gear units, bid-only skipped", got and got[1] and got[1].units, 1)

-- Closing keeps the house's reads for an hour: reopening shows them again, with their age.
fire("AUCTION_HOUSE_CLOSED")
eq("closed: nothing current", next(AHC.Visit.exact), nil)
got, info = nil, nil
clock = clock + 600
fire("AUCTION_HOUSE_SHOW")
runAll()
eq("reopened restores the deal", got and got[1] and got[1].id, 9)
eq("reopened items read", info and info.read, 2)
eq("reopened read time", info and info.newest, now)

-- Blackwater's reads are its own.
fire("AUCTION_HOUSE_CLOSED")
got, info = nil, nil
faction, subzone = nil, "Booty Bay"
fire("AUCTION_HOUSE_SHOW")
runAll()
eq("other house empty", info and info.read or 0, 0)
items[9] = {{buyoutAmount = 1000, quantity = 1}}
fire("ITEM_SEARCH_RESULTS_UPDATED", {itemID = 9})
runAll()
eq("other house reads", info and info.read, 1)

-- After an hour the reads are gone.
fire("AUCTION_HOUSE_CLOSED")
faction, subzone = "Horde", "Undercity"
clock = now + 3601
fire("AUCTION_HOUSE_SHOW")
runAll()
eq("expired", AHC.VisitInfo().read, 0)
eq("expired no deals", #(AHC.LastDeals or {}), 0)

-- A failure while judging is printed, not lost (the game hides Lua errors by default).
local judge = AHC.Judge
AHC.Judge = function() error("boom") end
fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
local ok2 = pcall(runAll)
eq("judging failure caught", ok2, true)
eq("judging failure printed", printed[#printed] and printed[#printed]:find("boom") ~= nil, true)
AHC.Judge = judge

-- /ahc house overrides; closing clears the visit and the override.
faction, subzone = nil, "Gadgetzan"
fire("AUCTION_HOUSE_SHOW")
eq("Gadgetzan unknown", AHC.Visit.house, nil)
SlashCmdList.AHC("house blackwater")
eq("override sets the house", AHC.Visit.house, 116)
fire("AUCTION_HOUSE_CLOSED")
eq("closed clears", next(AHC.Visit.exact), nil)
fire("AUCTION_HOUSE_SHOW")
eq("override cleared on close", AHC.Visit.house, nil)

if failures > 0 then
  out(failures .. " failed"); os.exit(1)
end
out("ok")
