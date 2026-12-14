-- Plain Lua tests for the craft line: lua addon/AHC/test/craft_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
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
    [1] = {st = "craft", p = -0.12, n = 10},
    [2] = {st = "wait", p = 0.08, n = 10},
    [3] = {st = "noprofit", p = -0.3, n = 10},
    [4] = {st = "short", p = 0, n = 10},
    [5] = {st = "new", p = 0, n = 10},
    [6] = {st = "craft", p = 0, n = 10},
    [7] = {st = "wait", p = 0.004, n = 10},
  }}

eq("craft", AHC.CraftLine(data, 1, now), "AHC: Craft now (12% under 3-day median)")
eq("wait", AHC.CraftLine(data, 2, now), "AHC: Wait to craft (8% over 3-day median)")
eq("noprofit", AHC.CraftLine(data, 3, now), "AHC: Cheap to craft, no profit")
eq("short: no line", AHC.CraftLine(data, 4, now), nil)
eq("new: no line", AHC.CraftLine(data, 5, now), nil)
eq("at the median", AHC.CraftLine(data, 6, now), "AHC: Craft now (at the 3-day median)")
eq("barely over", AHC.CraftLine(data, 7, now), "AHC: Wait to craft (just over 3-day median)")
eq("unknown item: no line", AHC.CraftLine(data, 99, now), nil)
eq("stale data: no line", AHC.CraftLine(data, 1, now + 6 * 3600 + 1), nil)
eq("no crafts table: no line", AHC.CraftLine({generated = now, items = {}}, 1, now), nil)
eq("no data: no line", AHC.CraftLine(nil, 1, now), nil)

if failures > 0 then print(failures .. " failed"); os.exit(1) end
print("ok")
