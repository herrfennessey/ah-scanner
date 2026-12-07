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

if failures > 0 then print(failures .. " failed"); os.exit(1) end
print("ok")
