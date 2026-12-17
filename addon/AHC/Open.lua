-- AHC open: after a full scan, searches the items that may be a ledge or a deal one at a time, since
-- only an item's own search gives its order book. Scan.lua reads the answers like any other search.
-- It steps aside while you search, buy or post, and stops when the auction house closes. Buying
-- always stays your click.
AHC = AHC or {}

local MAX = 60        -- items opened per full scan
local TICK = 0.1
local TIMEOUT = 4     -- seconds for an answer
local KEY_WAIT = 2    -- and for the client to load an item's info
local PAGES = 3       -- more pages asked for when the shelf may be past the first
local LOG_MAX = 1000  -- scans kept in AHC_LOG

local run             -- the items being opened, nil when idle
local heldUntil = 0   -- stay out of the way until then
local sending = false -- the search being sent is ours

local function hold(s) heldUntil = GetTime() + s end
for name, s in pairs({SendSearchQuery = 15, SendSellSearchQuery = 15, SendBrowseQuery = 5,
  StartCommoditiesPurchase = 30, ConfirmCommoditiesPurchase = 5, CancelCommoditiesPurchase = 5, PlaceBid = 5,
  PostCommodity = 5, PostItem = 5, CancelAuction = 5}) do
  if C_AuctionHouse[name] then
    hooksecurefunc(C_AuctionHouse, name, function() if not sending then hold(s) end end)
  end
end

-- AHC.OpenStatus: "opening 12 of 40", or nil when idle.
function AHC.OpenStatus()
  return run and ("opening %d of %d"):format(math.min(run.i, #run.ids), #run.ids) or nil
end

local function finish()
  local r = run
  run = nil
  local now = time()
  local rows = AHC.Judge(AHC_DATA, r.visit.house, r.visit, now)
  local ledges, deals = {}, 0
  for _, row in ipairs(rows) do
    if r.opened[row.id] and row.ledge then
      ledges[#ledges + 1] = {id = row.id, units = row.units, price = row.price, cost = row.cost, sell = row.sell, profit = row.profit}
    elseif not row.lead and not row.ledge then
      deals = deals + 1
    end
  end
  local secs = math.floor(GetTime() - r.start + 0.5)
  -- Saved by the game at logout or /reload, scans without a ledge too: how often they turn up, and how
  -- long the searches take.
  AHC_LOG = AHC_LOG or {}
  AHC_LOG[#AHC_LOG + 1] = {t = now, house = r.visit.house, tried = #r.ids, read = r.read, secs = secs, ledges = ledges}
  while #AHC_LOG > LOG_MAX do table.remove(AHC_LOG, 1) end
  if print then
    print(("AHC: opened %d of %d items in %d s: %d %s, %d %s"):format(r.read, #r.ids, secs, #ledges,
      #ledges == 1 and "ledge" or "ledges", deals, deals == 1 and "deal" or "deals"))
  end
  AHC.JudgeSoon()
end

local function nextItem()
  run.i, run.sent, run.before, run.since, run.tries, run.pages = run.i + 1, false, nil, GetTime(), 0, 0
end

local function send(id, key, info)
  run.before, run.sent, run.since, run.tries = AHC.Visit.exact[id], true, GetTime(), run.tries + 1
  sending = true
  -- By price: unit price for commodities, buyout for the rest.
  local ok = pcall(C_AuctionHouse.SendSearchQuery, key, {{sortOrder = info.isCommodity and 0 or 4, reverseSort = false}}, false)
  sending = false
  if not ok then nextItem() end
end

-- AHC.AskAgain: Scan.lua got an empty answer for an item. The game sometimes sends one while there are
-- listings (Auctionator asks again too), so the first is ignored and the search sent once more.
function AHC.AskAgain(id)
  if not run or run.ids[run.i] ~= id or not run.sent or run.tries >= 2 then return false end
  run.sent, run.since = false, GetTime()
  return true
end

local function step()
  local id = run.ids[run.i]
  if not id then return finish() end
  local now, ls = GetTime(), AHC.Visit.exact[id]
  if ls and ls ~= run.before then -- read, by us or by you
    if run.sent and run.pages < PAGES and C_AuctionHouse.HasFullCommoditySearchResults and run.commodity
      and not C_AuctionHouse.HasFullCommoditySearchResults(id) and AHC.LadderCut(AHC_DATA, AHC.Visit.house, id, ls, time()) then
      if now < heldUntil or not C_AuctionHouse.IsThrottledMessageSystemReady() then return end
      run.before, run.pages, run.since, run.tries = ls, run.pages + 1, now, 2
      C_AuctionHouse.RequestMoreCommoditySearchResults(id)
      return
    end
    run.read, run.opened[id] = run.read + 1, true
    return nextItem()
  end
  if run.sent then
    if now - run.since < TIMEOUT then return end
    if run.tries >= 2 then
      if run.pages > 0 then run.read, run.opened[id] = run.read + 1, true end -- its first page counts
      return nextItem()
    end
    run.sent, run.since = false, now -- dropped: once more
  end
  if now < heldUntil or not C_AuctionHouse.IsThrottledMessageSystemReady() then
    run.since = now
    return
  end
  local b = AHC.Visit.browse[id]
  if not b then return nextItem() end -- gone since the scan
  local key = b.key or C_AuctionHouse.MakeItemKey(id)
  local info = C_AuctionHouse.GetItemKeyInfo(key) -- without it loaded the game ignores the search
  if info then
    run.commodity = info.isCommodity
    send(id, key, info)
  elseif now - run.since > KEY_WAIT then
    nextItem()
  end
end

local function tick(r)
  if run ~= r then return end -- finished, stopped or replaced
  if AHC.Visit ~= r.visit then run = nil return end -- closed, or another auction house
  local ok, err = pcall(step)
  if not ok then
    run = nil
    if print then print("AHC: opening items: " .. tostring(err)) end
    return
  end
  if run == r then C_Timer.After(TICK, function() tick(r) end) end
end

-- AHC.OnFullScan is called by Scan.lua once a full scan has every result.
function AHC.OnFullScan()
  local ids = AHC.ToOpen(AHC_DATA, AHC.Visit.house, AHC.Visit, time(), MAX)
  run = nil
  if #ids == 0 then return end
  run = {ids = ids, i = 0, read = 0, opened = {}, start = GetTime(), visit = AHC.Visit}
  heldUntil = 0
  nextItem()
  tick(run)
end
