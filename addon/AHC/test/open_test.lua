-- Open.lua with Scan.lua against a stubbed auction house: lua addon/AHC/test/open_test.lua (from the
-- repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
local failures = 0
local out = print
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    out(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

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
    if f.events[event] then f.onEvent(f, event, ...) end
  end
end
-- A clock: timers run when it passes them.
local clock, timers = 0, {}
GetTime = function() return clock end
time = function() return 1000000 + math.floor(clock) end
C_Timer = {After = function(s, fn) timers[#timers + 1] = {at = clock + s, fn = fn} end}
local function run(secs)
  local stop = clock + secs
  while true do
    table.sort(timers, function(a, b) return a.at < b.at end)
    if not timers[1] or timers[1].at > stop then break end
    local t = table.remove(timers, 1)
    clock = math.max(clock, t.at)
    t.fn()
  end
  clock = stop
end

-- The server answers a search after 0.3 s from books[id]; empties[id] empty answers first, drops[id]
-- searches never answered, pages[id] = rows in the first page.
local browse, books, shown, full = {}, {}, {}, {}
local empties, drops, pages, ready, searched, noInfo = {}, {}, {}, true, {}, {}
C_AuctionHouse = {
  SendBrowseQuery = function() end,
  HasFullBrowseResults = function() return true end,
  GetBrowseResults = function() return browse end,
  IsThrottledMessageSystemReady = function() return ready end,
  MakeItemKey = function(id) return {itemID = id} end,
  GetItemKeyInfo = function(key) return not noInfo[key.itemID] and {isCommodity = true} or nil end,
  SendSearchQuery = function(key)
    local id = key.itemID
    searched[#searched + 1] = id
    if (drops[id] or 0) > 0 then drops[id] = drops[id] - 1 return end
    C_Timer.After(0.3, function()
      shown[id], full[id] = {}, true
      if (empties[id] or 0) > 0 then
        empties[id] = empties[id] - 1
      else
        for i, l in ipairs(books[id] or {}) do
          if i <= (pages[id] or 99) then shown[id][i] = l else full[id] = false end
        end
      end
      fire("COMMODITY_SEARCH_RESULTS_UPDATED", id)
    end)
  end,
  RequestMoreCommoditySearchResults = function(id)
    C_Timer.After(0.3, function()
      shown[id], full[id] = books[id], true
      fire("COMMODITY_SEARCH_RESULTS_ADDED", id)
    end)
  end,
  HasFullCommoditySearchResults = function(id) return full[id] end,
  GetNumCommoditySearchResults = function(id) return #(shown[id] or {}) end,
  GetCommoditySearchResultInfo = function(id, i) return shown[id][i] end,
  StartCommoditiesPurchase = function() end,
}
hooksecurefunc = function(t, name, fn)
  local orig = t[name]
  t[name] = function(...) orig(...); fn(...) end
end
UnitFactionGroup = function() return "Horde" end
GetSubZoneText = function() return "Undercity" end
SlashCmdList = {}
local printed = {}
print = function(s) printed[#printed + 1] = s end

AHC_DATA = {generated = 1000000, cut = {[113] = 0.05}, items = {}, minprofit = 10000, deals = {},
  ledgerule = {house = 113, profit = 30000, cost = 3200000, roi = 0.2, gap = 1.1, band = 1.05, clear = 12}, ledges = {}}
for id = 1, 5 do AHC_DATA.ledges[id] = {nm = "W" .. id, t = 3570, n = 1500, d = 30, v = {3570, 1500}} end
for _, f in ipairs({"Deals", "Ledges", "Scan", "Open"}) do dofile(dir .. "/" .. f .. ".lua") end

local function level(p, q, mine) return {unitPrice = p, quantity = q, owners = {mine and "player" or "X"}} end
local ledge = {level(2500, 100), level(3500, 600)}
local FULL = {searchString = "", sorts = {}, filters = {}, itemClassFilters = {}}
local function reset()
  fire("AUCTION_HOUSE_CLOSED")
  run(4000) -- past what's kept from before
  AHC_DATA.generated = time()
  books, shown, full, empties, drops, pages, searched, printed, noInfo, ready = {}, {}, {}, {}, {}, {}, {}, {}, {}, true
  AHC_LOG = nil
  fire("AUCTION_HOUSE_SHOW")
end
local function scan(ids, q)
  browse = {}
  for i, id in ipairs(ids) do browse[i] = {itemKey = {itemID = id}, minPrice = 2500, totalQuantity = 9000 - 2000 * i} end
  C_AuctionHouse.SendBrowseQuery(q or FULL)
  fire("AUCTION_HOUSE_BROWSE_RESULTS_UPDATED")
end
local function rows() local n = 0 for _, r in ipairs(AHC.LastDeals or {}) do if r.ledge then n = n + 1 end end return n end

-- A full scan opens what may be a ledge, and says what it found.
reset()
books[1], books[2] = ledge, {level(2500, 5000), level(3500, 10)}
scan({1, 2, 99})
run(0.25)
eq("status while opening", AHC.OpenStatus(), "opening 1 of 2")
run(10)
eq("opened one at a time", table.concat(searched, ","), "1,2")
eq("one ledge", rows(), 1)
eq("status when done", AHC.OpenStatus(), nil)
eq("says so", printed[1], "AHC: opened 2 of 2 items in 1 s: 1 ledge, 0 deals")
eq("logged", AHC_LOG and #AHC_LOG == 1 and AHC_LOG[1].ledges[1].profit, 79500)
eq("logged searches", AHC_LOG and AHC_LOG[1].read, 2)

-- Only a full scan does.
reset()
scan({1}, {searchString = "x"})
run(10)
eq("a narrower search opens nothing", #searched, 0)

-- Throttled: waits.
reset()
books[1], ready = ledge, false
scan({1})
run(20)
eq("throttled", #searched, 0)
ready = true
run(2)
eq("then searched", rows(), 1)

-- An empty answer and a dropped search are asked again, once.
reset()
books[1], books[2], empties[1], drops[2] = ledge, ledge, 1, 1
scan({1, 2})
run(20)
eq("asked again", table.concat(searched, ","), "1,1,2,2")
eq("both found", rows(), 2)
reset()
drops[1], books[2] = 9, ledge
scan({1, 2})
run(20)
eq("given up after two", table.concat(searched, ","), "1,1,2")
eq("says one wasn't read", printed[1] and printed[1]:match("opened (%d of %d)"), "1 of 2")

-- Sold out: gone after the second empty answer.
reset()
scan({1})
run(20)
eq("sold out read as empty", AHC.Visit.exact[1] and #AHC.Visit.exact[1], 0)

-- The game ignores searches for items it hasn't loaded: wait a little, then go on.
reset()
books[2], noInfo[1] = ledge, true
scan({1, 2})
run(20)
eq("item never loaded skipped", table.concat(searched, ","), "2")

-- The shelf is past the first page: ask for more.
reset()
books[1], pages[1] = ledge, 1
scan({1})
run(10)
eq("next page read", rows(), 1)

-- Your own search or purchase comes first.
reset()
for id = 1, 3 do books[id] = ledge end
scan({1, 2, 3})
run(0.2)
C_AuctionHouse.SendSearchQuery({itemID = 5})
run(10)
eq("out of your way", table.concat(searched, ","), "1,5")
run(10)
eq("then goes on", table.concat(searched, ","), "1,5,2,3")
reset()
books[1], books[2] = ledge, ledge
scan({1, 2})
run(0.2)
C_AuctionHouse.StartCommoditiesPurchase(1, 100)
run(25)
eq("waits for your purchase", table.concat(searched, ","), "1")

-- Closing stops it.
reset()
books[1], books[2] = ledge, ledge
scan({1, 2})
run(0.2)
fire("AUCTION_HOUSE_CLOSED")
run(10)
eq("closed", table.concat(searched, ","), "1")
eq("closed status", AHC.OpenStatus(), nil)

-- Your own cheap listing can't be bought out.
reset()
books[1] = {level(2500, 100, true), level(3500, 600)}
scan({1})
run(10)
eq("own listing", rows(), 0)

-- Without ledge data (an older NUC) nothing is opened and nothing breaks.
reset()
local l = AHC_DATA.ledges
AHC_DATA.ledges = nil
scan({1})
run(10)
eq("no ledge data", #searched, 0)
AHC_DATA.ledges = l

-- A ledge leaves the list 15 minutes after it was read, with nothing else happening there.
local function ledges()
  local n = 0
  for _, r in ipairs(AHC.LastDeals or {}) do n = n + (r.ledge and 1 or 0) end
  return n
end
reset()
books[1], books[2] = ledge, ledge
scan({1})
run(300)
eq("ledge listed", ledges(), 1)
fire("AUCTION_HOUSE_CLOSED")
run(10)
fire("AUCTION_HOUSE_SHOW")
run(10)
eq("ledge listed again after reopening", ledges(), 1)
C_AuctionHouse.SendSearchQuery({itemID = 2}) -- a newer one
run(10)
eq("two ledges listed", ledges(), 2)
run(600)
eq("the older one has expired", ledges(), 1)
run(330)
eq("both have expired", ledges(), 0)
local judged = 0
local onDeals = AHC.OnDeals
AHC.OnDeals = function(...) judged = judged + 1; return onDeals(...) end
run(3600)
eq("no ledge left, no more judging", judged, 0)
AHC.OnDeals = onDeals

if failures > 0 then
  out(failures .. " failed"); os.exit(1)
end
out("ok")
