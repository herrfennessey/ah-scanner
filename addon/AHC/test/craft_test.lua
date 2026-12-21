-- Plain Lua tests for the craft line: lua addon/AHC/test/craft_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
dofile(dir .. "/Deals.lua")
dofile(dir .. "/Decide.lua")

local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

local now = 1000000
local data = {v = 2, generated = now, start = now, cut = {}, items = {},
  crafts = {
    [1] = {st = "now", n = 36700},
    [2] = {st = "hold", n = 700, r = 10400},
    [3] = {st = "hold", n = -300, r = 10400},
    [4] = {st = "craft", p = -0.12}, -- from a data file older than this code
    [5] = {st = "wait", p = 0.08},
  }}

eq("craft", AHC.CraftLine(data, 1, now), "AHC: Craft now, +3g67s a craft")
eq("hold", AHC.CraftLine(data, 2, now), "AHC: +7s a craft now, +1g04s if the price recovers")
eq("hold at a loss", AHC.CraftLine(data, 3, now), "AHC: -3s a craft now, +1g04s if the price recovers")
eq("old craft entry: no line", AHC.CraftLine(data, 4, now), nil)
eq("old wait entry: no line", AHC.CraftLine(data, 5, now), nil)
eq("unknown item: no line", AHC.CraftLine(data, 99, now), nil)
eq("stale data: no line", AHC.CraftLine(data, 1, now + 6 * 3600 + 1), nil)
eq("no crafts table: no line", AHC.CraftLine({generated = now, items = {}}, 1, now), nil)
eq("no data: no line", AHC.CraftLine(nil, 1, now), nil)

if failures > 0 then print(failures .. " failed"); os.exit(1) end
print("ok")
