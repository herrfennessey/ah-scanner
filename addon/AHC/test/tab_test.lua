-- The AHC auction house tab (DealsUI.lua) against stubbed frames and LibAHTab:
-- lua addon/AHC/test/tab_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
local failures = 0
local out = print
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    out(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

-- Permissive frames: any method (capitalised, as in the game) is a no-op unless defined here.
local frames = {}
local function obj(t)
  return setmetatable(t or {}, {__index = function(_, k)
    if type(k) == "string" and k:match("^%u") then return function() end end
  end})
end
local function fontString()
  local fs = obj({})
  function fs:SetText(t) self.text = t end
  function fs:GetText() return self.text end
  function fs:Show() self.shown = true end
  function fs:Hide() self.shown = false end
  return fs
end
CreateFrame = function(kind, name, parent, template)
  local f = obj({kind = kind, events = {}, scripts = {}, shown = true, template = template})
  function f:RegisterEvent(e) self.events[e] = true end
  function f:SetScript(s, fn) self.scripts[s] = fn end
  function f:HookScript(s, fn) self.scripts[s] = fn end
  function f:Show() self.shown = true; if self.scripts.OnShow then self.scripts.OnShow(self) end end
  function f:Hide() self.shown = false end
  function f:IsShown() return self.shown end
  function f:CreateFontString() return fontString() end
  function f:CreateTexture() local t = obj({}); function t:SetTexture(x) self.tex = x end; return t end
  function f:SetDataProvider(dp) self.dp = dp end
  function f:SetText(t) self.text = t end
  function f:GetText() return self.text end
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
local queue = {}
C_Timer = {After = function(_, fn) queue[#queue + 1] = fn end}
local function runAll()
  local n = 0
  while #queue > 0 and n < 1000 do table.remove(queue, 1)(); n = n + 1 end
end
local view
CreateScrollBoxListLinearView = function()
  view = obj({})
  function view:SetElementInitializer(_, fn) self.init = fn end
  return view
end
ScrollUtil = {InitScrollBoxListWithScrollBar = function() end}
CreateDataProvider = function(rows) return {rows = rows} end
C_Item = {GetItemIconByID = function(id) return "icon" .. id end}
GetSubZoneText = function() return "Undercity" end
time = os.time
local searched
C_AuctionHouse = {MakeItemKey = function(id) return {itemID = id} end,
  SendSearchQuery = function(key) searched = key.itemID end}

-- LibAHTab, as Auctionator ships it.
local tabs = {}
local lib = {}
function lib:DoesIDExist(id) return tabs[id] ~= nil end
function lib:CreateTab(id, frame, text, header)
  tabs[id] = CreateFrame("Button"); tabs[id].frame, tabs[id].text, tabs[id].header = frame, text, header
  tabs[#tabs + 1] = id
end
function lib:GetButton(id) return tabs[id] end
LibStub = function(name, silent)
  if name == "LibAHTab-1-0" then return lib end
  if not silent then error("no " .. name) end
end

local now = os.time()
AHC_DATA = {v = 2, generated = now - 12 * 60, start = now, cut = {}, items = {}, minprofit = 10000,
  deals = {[2] = {nm = "Thunderwood", b = {}}}}
dofile(dir .. "/Deals.lua")
dofile(dir .. "/Want.lua")
AHC.Visit = {house = 113, browse = {}, exact = {}}
dofile(dir .. "/DealsUI.lua")

-- Auctionator makes its tabs a moment after the auction house shows: ours waits and comes after.
Auctionator = {API = {v1 = {}}}
AuctionHouseFrame = CreateFrame("Frame")
fire("AUCTION_HOUSE_SHOW")
runAll()
eq("waits for Auctionator's tabs", tabs.AHC, nil)
AuctionatorAHTabsContainer = CreateFrame("Frame")
fire("AUCTION_HOUSE_SHOW")
runAll()
eq("tab made", tabs.AHC ~= nil, true)
eq("tab label", tabs.AHC and tabs.AHC.text, "AHC")
eq("tab header", tabs.AHC and tabs.AHC.header, "AHC Deals")
fire("AUCTION_HOUSE_SHOW")
runAll()
eq("one tab", #tabs, 1)

local T = AHC.Tab
eq("before a scan", T.empty.text, "Run Auctionator's full scan, or search, to find bargains")

-- Deals fill the tab; the popup stays shut.
local rows = {
  {id = 2, name = "Thunderwood", units = 40, price = 12000, limit = 14500, sell = 18000, sellHouse = 113, play = "hold", profit = 380000},
  {id = 3, name = "Arcanite Bar", lead = true, price = 300000, limit = 320000, sell = 360000, sellHouse = 116, play = "check_in", profit = 200000},
}
AHC.ShowDeals(rows, {read = 1234})
eq("popup shut", AHC.DealsFrame:IsShown(), false)
eq("status", T.status.text, "Horde, data 12 min old, 1234 items read, 2 bargains")
eq("rows", T.box.dp and #T.box.dp.rows, 2)
eq("empty hidden", T.empty.shown, false)
eq("tab count", tabs.AHC.text, "AHC (2)")

-- A row: icon, name, quantity, prices, resell, profit; a lead says to open it.
local b = CreateFrame("Button")
view.init(b, rows[1])
eq("icon", b.icon.tex, "icon2")
eq("name", b.cells.item.text, "Thunderwood")
eq("qty", b.cells.qty.text, "40")
eq("price", b.cells.price.text, "1g20s")
eq("limit", b.cells.limit.text, "1g45s")
eq("resell", b.cells.resell.text, "1g80s on Horde, hold")
eq("profit", b.cells.profit.text, "+38g")
view.init(b, rows[2])
eq("lead qty", b.cells.qty.text, "open item")
eq("lead profit", b.cells.profit.text, "up to +20g")
eq("lead resell", b.cells.resell.text, "36g on Blackwater, check in")
b.scripts.OnClick(b)
eq("click searches", searched, 3)

-- Switching tabs and back keeps the list.
T:Hide()
T:Show()
eq("kept", T.box.dp and #T.box.dp.rows, 2)

AHC.ShowDeals({rows[1]}, {read = 7143})
eq("one bargain", T.status.text, "Horde, data 12 min old, 7143 items read, 1 bargain")

AHC.ShowDeals(rows, {read = 7143, newest = now - 6 * 60})
eq("read age", T.status.text, "Horde, data 12 min old, 7143 items read 6 min ago, 2 bargains")

-- Nothing found, after items were read.
AHC.ShowDeals({}, {read = 50})
eq("none found", T.empty.text, "No bargains among 50 items read")
eq("empty shown", T.empty.shown, true)
eq("tab plain", tabs.AHC.text, "AHC")

-- What your lists need comes first; only what to buy now counts on the tab.
local wants = {
  {want = true, id = 6, name = "Ace of Beasts", list = "Beasts Deck", left = 1, units = 1, limit = 120000, price = 100000, state = "buy"},
  {want = true, id = 5, name = "Two of Beasts", list = "Beasts Deck", left = 1, limit = 130000, price = 200000, state = "wait"},
  {want = true, id = 4, name = "Living Essence", list = "Living Crown", left = 20, limit = 57000, state = "unseen"},
}
AHC.ShowDeals({}, {read = 50, wants = wants})
eq("wants fill the tab", #T.box.dp.rows, 3)
eq("wants count", tabs.AHC.text, "AHC (1)")
eq("wants, not empty", T.empty.shown, false)
eq("wants status", T.status.text, "Horde, data 12 min old, 50 items read, 1 to buy for your lists, 0 bargains")
view.init(b, wants[1])
eq("want qty", b.cells.qty.text, "1 of 1")
eq("want limit", b.cells.limit.text, "12g")
eq("want for", b.cells.resell.text, "for Beasts Deck")
eq("want verdict", b.cells.profit.text, "Buy now")
view.init(b, wants[2])
eq("wait", b.cells.profit.text, "Wait")
view.init(b, wants[3])
eq("unseen price", b.cells.price.text, "-")
eq("unseen need", b.cells.qty.text, "need 20")

-- Closing the auction house clears it for the next visit.
AHC.ShowDeals(rows, {read = 1234})
fire("AUCTION_HOUSE_CLOSED")
eq("cleared", T.box.dp and #T.box.dp.rows, 0)

if failures > 0 then
  out(failures .. " failed"); os.exit(1)
end
out("ok")
