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
local complete = true -- the client holds every result of the last query
C_AuctionHouse = {
  SendBrowseQuery = function() end,
  SearchForItemKeys = function() end,
  HasFullBrowseResults = function() return complete end,
  GetBrowseResults = function() return browse end,
  GetNumCommoditySearchResults = function(id) return #(commodity[id] or {}) end,
  GetCommoditySearchResultInfo = function(id, i) return commodity[id][i] end,
  GetNumItemSearchResults = function(key) return #(items[key.itemID] or {}) end,
  GetItemSearchResultInfo = function(key, i) return items[key.itemID][i] end,
}
hooksecurefunc = function(t, name, fn)
  local orig = t[name]
  if not orig then error("hooksecurefunc(): " .. name .. " is not a function") end
  t[name] = function(...) orig(...); fn(...) end
end
local FULL = {searchString = "", sorts = {}, filters = {}, itemClassFilters = {}} -- Auctionator's full scan
-- search sends a query and brings its first results.
local function search(results, query)
  C_AuctionHouse.SendBrowseQuery(query or {searchString = "x", sorts = {}, filters = {}, itemClassFilters = {}})
  browse = results
  fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
end
local function row(id, min, qty) return {itemKey = {itemID = id}, minPrice = min, totalQuantity = qty or 10} end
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
search({{itemKey = {itemID = 7}, minPrice = 500, totalQuantity = 100}})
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
search({{itemKey = {itemID = 7}, minPrice = 600, totalQuantity = 10}})
runAll()
eq("newer browse", got and got[1] and got[1].lead, true)
search({{itemKey = {itemID = 7}, minPrice = 0, totalQuantity = 0}})
runAll()
eq("browse none left", got and #got, 0)

-- Gear: item search results carry the buyout for the auction.
items[9] = {{buyoutAmount = 40000, quantity = 1}, {buyoutAmount = 0, quantity = 1}}
fire("ITEM_SEARCH_RESULTS_UPDATED", {itemID = 9})
runAll()
eq("gear deal", got and got[1] and got[1].id, 9)
eq("gear units, bid-only skipped", got and got[1] and got[1].units, 1)

-- Identical auctions share a line: quantity counts them and the buyout is for each.
items[9] = {{buyoutAmount = 40000, quantity = 9}}
fire("ITEM_SEARCH_RESULTS_UPDATED", {itemID = 9})
runAll()
eq("grouped gear price is per item", AHC.Visit.exact[9][1].unit, 40000)
eq("grouped gear count", AHC.Visit.exact[9][1].count, 9)
eq("grouped gear deal price", got and got[1] and got[1].price, 40000)
items[9] = {{buyoutAmount = 40000, quantity = 1}}
fire("ITEM_SEARCH_RESULTS_UPDATED", {itemID = 9})
runAll()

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
search({row(7, 500)})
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

-- Results left over from the other auction house are not this one's, however they arrive.
fire("AUCTION_HOUSE_CLOSED")
clock = clock + 7200
local function visit(f, z)
  fire("AUCTION_HOUSE_CLOSED")
  faction, subzone = f, z
  fire("AUCTION_HOUSE_SHOW")
  runAll()
end
local function min(id) return AHC.Visit.browse[id] and AHC.Visit.browse[id].min end
visit("Horde", "Undercity")
search({row(7, 500), row(8, 500)})
visit(nil, "Booty Bay")
fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
fire("AUCTION_HOUSE_BROWSE_RESULTS_ADDED", {row(8, 500)})
runAll()
eq("leftover results ignored", AHC.VisitInfo().read, 0)
search({row(7, 3000)})
eq("this house's results read", min(7), 3000)
eq("only this house's", AHC.VisitInfo().read, 1)
visit("Horde", "Undercity")
eq("Horde's reads untouched", min(7), 500)
C_AuctionHouse.SearchForItemKeys({})
browse = {row(7, 450)}
fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
eq("item key searches are read too", min(7), 450)

-- The client fires UPDATED again, without a query, when one item's line in the list changes: only
-- that line is news, and an opened item keeps its listings.
search({row(7, 500), row(8, 500), row(9, 500)})
local read = clock
commodity[7] = {{unitPrice = 3000, quantity = 10}}
fire("COMMODITY_SEARCH_RESULTS_UPDATED", 7)
clock = clock + 600
browse = {row(7, 2900), row(8, 500), row(9, 700)}
fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
runAll()
eq("opened item keeps its listings", AHC.Visit.exact[7] and AHC.Visit.exact[7][1].unit, 3000)
local again = false
for _, r in ipairs(AHC.LastDeals) do again = again or r.id == 7 end
eq("opened item not a lead again", again, false)
eq("unchanged line keeps its age", AHC.Visit.browse[8].at, read)
eq("changed line updated", min(9), 700)
eq("changed line read now", AHC.Visit.browse[9].at, clock)
search({row(7, 2800)})
eq("a new search is newer than the opened item", min(7), 2800)
eq("and replaces its listings", AHC.Visit.exact[7], nil)

-- A completed full scan drops what it no longer finds; an unfinished or narrower one doesn't.
visit("Horde", "Undercity")
search({row(7, 500), row(8, 500), row(9, 500)}, FULL)
fire("ITEM_SEARCH_RESULTS_UPDATED", {itemID = 9})
clock = clock + 60
search({row(7, 600)})
eq("a search for one item drops nothing", min(8), 500)
search({row(7, 600)}, {searchString = "", sorts = {}, filters = {}, itemClassFilters = {{classID = 2}}})
eq("a category drops nothing", min(8), 500)
complete = false
search({row(7, 600)}, FULL)
eq("an unfinished full scan drops nothing", min(8), 500)
clock = clock + 60
fire("COMMODITY_SEARCH_RESULTS_UPDATED", 7)
commodity[5] = {{unitPrice = 5, quantity = 5}}
fire("COMMODITY_SEARCH_RESULTS_UPDATED", 5)
complete = true
fire("AUCTION_HOUSE_BROWSE_RESULTS_ADDED", {row(10, 100)})
runAll()
eq("finished: sold-out lead dropped", min(8), nil)
eq("finished: sold-out opened item dropped", AHC.Visit.exact[9], nil)
eq("finished: item opened during the scan kept", AHC.Visit.exact[5] ~= nil, true)
eq("finished: first page kept", AHC.Visit.exact[7] ~= nil, true)
eq("finished: last page kept", min(10), 100)
clock = clock + 60
search({}, FULL)
eq("an empty full scan is a failed one", min(10), 100)

if failures > 0 then
  out(failures .. " failed"); os.exit(1)
end
out("ok")
