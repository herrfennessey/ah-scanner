-- DealsUI.lua against stubbed WoW globals: lua addon/AHC/test/dealsui_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

-- WoW stubs: frames that remember text, visibility and scripts.
local frames = {}
local function fontString()
  local fs = {}
  function fs:SetText(t) self.text = t end
  function fs:GetText() return self.text end
  local noop = function() end
  fs.SetPoint, fs.SetJustifyH, fs.SetWidth, fs.SetWordWrap = noop, noop, noop, noop
  return fs
end
CreateFrame = function(kind, name)
  local f = {kind = kind, events = {}, scripts = {}, shown = true}
  local noop = function() end
  for _, m in ipairs({"SetSize", "SetPoint", "ClearAllPoints", "SetMovable", "EnableMouse", "RegisterForDrag",
    "SetBackdrop", "SetFrameStrata", "SetClampedToScreen", "SetHighlightTexture", "StartMoving", "StopMovingOrSizing"}) do
    f[m] = noop
  end
  function f:RegisterEvent(e) self.events[e] = true end
  function f:SetScript(s, fn) self.scripts[s] = fn end
  function f:Show() self.shown = true end
  function f:Hide() self.shown = false end
  function f:IsShown() return self.shown end
  function f:CreateFontString() return fontString() end
  if name then _G[name] = f end
  frames[#frames + 1] = f
  return f
end
UIParent = CreateFrame("Frame")
local function fire(event, ...)
  for _, f in ipairs(frames) do
    if f.events[event] and f.scripts.OnEvent then f.scripts.OnEvent(f, event, ...) end
  end
end
local subzone = "Booty Bay"
GetSubZoneText = function() return subzone end
time = os.time
local queried
C_AuctionHouse = {
  MakeItemKey = function(id) return {itemID = id} end,
  SendSearchQuery = function(key, sorts, split) queried = {key, sorts, split} end,
}

local now = os.time()
AHC_DATA = {v = 2, generated = now - 35 * 60, start = now, cut = {}, items = {}, minprofit = 10000,
  deals = {[2] = {nm = "Thunderwood", b = {}}, [1] = {nm = "Aardvark Hide", b = {}}}}

dofile(dir .. "/Deals.lua")
dofile(dir .. "/Want.lua")
AHC.Visit = {house = 116, listings = {}}
dofile(dir .. "/DealsUI.lua")

local F = AHC.DealsFrame
eq("ShowDeals is the deals handler", AHC.OnDeals, AHC.ShowDeals)
eq("hidden at first", F:IsShown(), false)

local rows = {}
for i = 1, 12 do
  rows[i] = {id = i, name = "Item " .. i, units = i, price = 100, limit = 200, sell = 300, sellHouse = 113, play = "hold",
    profit = 100000 - i}
end
AHC.ShowDeals(rows)
eq("shown", F:IsShown(), true)
eq("header", F.title:GetText(), "AHC deals - Blackwater (Booty Bay), data 35 min old")
eq("first row", F.rows[1].text:GetText(), AHC.DealLine(rows[1]))
eq("tenth row", F.rows[10].text:GetText(), AHC.DealLine(rows[10]))
eq("only ten rows", F.rows[11], nil)

AHC.ShowDeals({rows[1]})
eq("second row hidden", F.rows[2]:IsShown(), false)

AHC.Visit.house = nil
AHC.ShowDeals({rows[1]})
eq("unknown house header", F.title:GetText(), "AHC deals - house unknown: /ahc house horde|blackwater")
AHC.Visit.house = 113
subzone = "Orgrimmar"
AHC.ShowDeals({rows[1]})
eq("horde header", F.title:GetText(), "AHC deals - Horde, data 35 min old")

AHC.ShowDeals({})
eq("no deals hides", F:IsShown(), false)

-- Items read but no bargain among them: the window says so instead of staying shut.
AHC.ShowDeals({}, {read = 1234})
eq("nothing found shown", F:IsShown(), true)
eq("nothing found line", F.rows[1].text:GetText(), "No bargains among 1234 items read")
eq("nothing found not clickable", F.rows[1].id, nil)
eq("nothing found one line", F.rows[2]:IsShown(), false)
AHC.ShowDeals({}, {read = 0})
eq("nothing read hides", F:IsShown(), false)

-- Clicking a row searches the item: without Auctionator, the AH's own item search (every listing).
AHC.ShowDeals({rows[1]})
F.rows[1].scripts.OnClick(F.rows[1])
eq("searched item", queried and queried[1] and queried[1].itemID, 1)

-- Closing the AH hides the window.
fire("AUCTION_HOUSE_CLOSED")
eq("closed hides", F:IsShown(), false)

-- No Auctionator, no error and nothing made.
local ok = pcall(fire, "PLAYER_LOGIN")
eq("login without Auctionator", ok, true)

-- With Auctionator: search through it, and delete the "AHC Watch" list of earlier versions at login.
local searched, made
Auctionator = {API = {v1 = {
  MultiSearchExact = function(caller, terms) searched = {caller, terms[1]} end,
  ConvertToSearchString = function(_, term) return term.searchString .. (term.isExact and "!" or "") end,
  CreateShoppingList = function(caller, name, strs) made = {caller, name, table.concat(strs, ",")} end,
}}}
AHC.SearchItem("Thunderwood", 2)
eq("Auctionator search caller", searched and searched[1], "AHC")
eq("Auctionator search term", searched and searched[2], "Thunderwood")
fire("PLAYER_LOGIN")
eq("no watch list made", made, nil)
local names = {["AHC Watch"] = 1, ["My list"] = 2}
Auctionator.Shopping = {ListManager = {GetIndexForName = function(_, n) return names[n] end,
  Delete = function(_, n) assert(names[n], "List doesn't exist"); names[n] = nil end}}
fire("PLAYER_LOGIN")
eq("old watch list deleted", names["AHC Watch"], nil)
eq("your own lists kept", names["My list"], 2)
fire("PLAYER_LOGIN") -- and nothing to delete the next time

-- Your Tracker lists: a second shopping list, emptied (not left stale) once you have everything.
local lists = {}
Auctionator.API.v1.CreateShoppingList = function(_, name, strs) lists[name] = table.concat(strs, ",") end
Auctionator.API.v1.GetShoppingListItems = function(_, name) if not lists[name] then error("no list") end return {} end
fire("PLAYER_LOGIN")
eq("nothing needed, no list made", lists["AHC Shopping"], nil)
AHC_DATA.wants = {[5] = {nm = "Two of Beasts", f = "Beasts Deck", n = 1, l = 1, u = 130000}, [6] = {nm = "Ace of Beasts", f = "Beasts Deck", n = 1, l = 1, u = 120000}}
fire("PLAYER_LOGIN")
eq("shopping list", lists["AHC Shopping"], "Ace of Beasts!,Two of Beasts!")
AHC.Held = function(id) return id == 5 and 1 or 0 end
fire("PLAYER_LOGIN")
eq("what you carry is left out", lists["AHC Shopping"], "Ace of Beasts!")
AHC_DATA.wants = nil
fire("PLAYER_LOGIN")
eq("emptied when done", lists["AHC Shopping"], "")
AHC.Held = nil

-- The window shows what to buy now before the deals, not what to wait for.
local want = {want = true, id = 6, name = "Ace of Beasts", list = "Beasts Deck", left = 1, units = 1, limit = 120000, price = 100000, state = "buy"}
AHC.ShowDeals({rows[1]}, {read = 5, wants = {want, {want = true, id = 5, name = "Two", list = "Beasts Deck", left = 1, limit = 1, price = 2, state = "wait"}}})
eq("want first", F.rows[1].text:GetText(), "Buy Ace of Beasts at 10g (up to 12g), for Beasts Deck")
eq("then deals", F.rows[2].text:GetText(), AHC.DealLine(rows[1]))
eq("no waiting ones", F.rows[3]:IsShown(), false)

-- A ledge must be bought whole: the quantity says so.
if AHC.DealCells then
  local c = AHC.DealCells({id = 7, name = "Widget", ledge = true, units = 100, price = 2500, limit = 2500, cost = 250000,
    sell = 3500, sellHouse = 113, play = "ledge", profit = 79500})
  eq("ledge quantity", c.qty, "all 100")
  eq("ledge resell", c.resell:match("on Horde, ledge$") ~= nil, true)
  c = AHC.DealCells({id = 7, name = "Widget", ledge = true, units = 100, price = 2500, limit = 2500, cost = 250000,
    sell = 3500, sellHouse = 113, play = "ledge", profit = 79500, hours = 5})
  eq("ledge hours to sell out", c.resell:match("on Horde, ledge, ~5 h$") ~= nil, true)
end

if failures > 0 then
  print(failures .. " failed"); os.exit(1)
end
print("ok")
