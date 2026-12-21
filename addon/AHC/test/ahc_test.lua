-- AHC.lua against stubbed WoW globals: lua addon/AHC/test/ahc_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

-- WoW stubs: no global GetItemInfo (as on this client), an item the cache hasn't loaded, a count.
local hooked
hooksecurefunc = function(tbl, name, fn) hooked = fn end
Auctionator = {Tooltip = {ShowTipWithPricingDBKey = function() end}}
local count = 0
C_Item = {GetItemInfo = function() return nil end, GetItemCount = function() return count end}
time, date = os.time, os.date
local now = os.time()
AHC_DATA = {v = 1, generated = now, start = now - now % 3600, cut = {[113] = 0.05},
  items = {[8170] = {best = 113, h = {[113] = {f = 1000, d = 0, w = 43200, s = ("S"):rep(48)}}}}}

local function tooltip()
  local lines = {}
  return {lines = lines, GetName = function() return "TestTip" end, NumLines = function() return #lines end,
    AddLine = function(self, text) lines[#lines + 1] = text; _G["TestTipTextLeft" .. #lines] = {GetText = function() return text end} end,
    Show = function() end}
end

dofile(dir .. "/Deals.lua")
dofile(dir .. "/Decide.lua")
dofile(dir .. "/AHC.lua")
local link = "|cffffffff|Hitem:8170::::::::60:::::|h[Rugged Leather]|h|r"

local tip = tooltip()
local ok, err = pcall(hooked, tip, {"8170"}, link)
eq("uncached item raises no error", ok, true)
eq("not in your bags: no line", #tip.lines, 0)

count = 3
tip = tooltip()
ok, err = pcall(hooked, tip, {"8170"}, link)
eq("in bags raises no error", ok and true or err, true)
eq("in bags: one line", tip.lines[1], "AHC: Sell")
pcall(hooked, tip, {"8170"}, link)
eq("a refresh adds no second line", #tip.lines, 1)

-- A client without either item-count API still gets the line (the check fails open).
C_Item.GetItemCount = nil
tip = tooltip()
pcall(hooked, tip, {"8170"}, link)
eq("no count API: line still shows", tip.lines[1], "AHC: Sell")

-- A product with a craft signal gets the craft line even when not in your bags, once; in your
-- bags with a sell/hold entry too, it gets both lines.
C_Item.GetItemCount = function() return count end
count = 0
AHC_DATA.crafts = {[15564] = {st = "craft", p = -0.12, n = 10}, [8170] = {st = "wait", p = 0.08, n = 10}}
local kit = "|cffffffff|Hitem:15564::::::::60:::::|h[Rugged Armor Kit]|h|r"
tip = tooltip()
ok, err = pcall(hooked, tip, {"15564"}, kit)
eq("craft line raises no error", ok and true or err, true)
eq("craft line without the item", tip.lines[1], "AHC: Craft now (12% under 3-day median)")
pcall(hooked, tip, {"15564"}, kit)
eq("a refresh adds no second craft line", #tip.lines, 1)
count = 3
tip = tooltip()
pcall(hooked, tip, {"8170"}, link)
eq("in bags: sell line", tip.lines[1], "AHC: Sell")
eq("in bags: craft line too", tip.lines[2], "AHC: Wait to craft (8% over 3-day median)")
pcall(hooked, tip, {"8170"}, link)
eq("a refresh adds neither again", #tip.lines, 2)

-- An item too thin for sell/hold advice still gets a price, once, and only when you hold it.
AHC_DATA.prices = {[13468] = {[113] = {p = 2390000, u = 2390000}}}
local lotus = "|cffffffff|Hitem:13468::::::::60:::::|h[Black Lotus]|h|r"
tip = tooltip()
ok, err = pcall(hooked, tip, {"13468"}, lotus)
eq("price only raises no error", ok and true or err, true)
eq("price only", tip.lines[1], "AHC: List at 239g (none listed; buyers usually pay this)")
pcall(hooked, tip, {"13468"}, lotus)
eq("a refresh adds no second price", #tip.lines, 1)
count = 0
tip = tooltip()
pcall(hooked, tip, {"13468"}, lotus)
eq("price only, not in bags: no line", #tip.lines, 0)

-- A refresh adds no second line when a vendor pays more either.
count = 1
AHC_DATA.prices[13468][113].v = 9990000
tip = tooltip()
pcall(hooked, tip, {"13468"}, lotus)
pcall(hooked, tip, {"13468"}, lotus)
eq("vendor line once", #tip.lines, 1)
eq("vendor line", tip.lines[1], "AHC: Vendor it for 999g (list price only 239g)")

-- A soulbound item can't be listed.
count = 1
ITEM_SOULBOUND = "Soulbound"
tip = tooltip()
tip:AddLine("Soulbound")
pcall(hooked, tip, {"13468"}, lotus)
eq("soulbound: no line", #tip.lines, 1)

if failures > 0 then print(failures .. " failed"); os.exit(1) end
print("ok")
