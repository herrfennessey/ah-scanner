-- AHC scan: reads what the auction house shows and hands the deals in it to AHC.OnDeals. WoW Forever
-- has the modern auction house (C_AuctionHouse) without ReplicateItems: Auctionator's full scan is
-- a browse, which gives each item's cheapest price and total units only (leads); opening an item
-- (a commodity or item search) gives every listing (exact deals).
-- Open.lua opens the promising ones by itself after a full scan.
AHC = AHC or {}
AHC.OnDeals = AHC.OnDeals or function() end

local override -- "horde" | "blackwater" from /ahc house, until the AH closes
local KEEP = 3600 -- reads are kept this long, per house, across closing the auction house

-- Each house's reads (browse and exact, each item stamped with when it was read) outlive the visit,
-- so closing the auction house by accident doesn't lose a scan. AHC.Visit is the current house's.
local visits = {}

local function newVisit(house)
  AHC.Visit = house and visits[house] or {house = house, exact = {}, browse = {}}
  if house then visits[house] = AHC.Visit end
end
newVisit(nil)

-- prune drops reads older than KEEP.
local function prune(v, now)
  for _, t in ipairs({v.browse, v.exact}) do
    for id, r in pairs(t) do
      if (r.at or 0) < now - KEEP then t[id] = nil end
    end
  end
end

-- AHC.DetectHouse: the faction's own auctioneer says "Horde"; Blackwater's (Booty Bay) says nothing.
function AHC.DetectHouse(faction, subzone, ov)
  if ov == "horde" then return 113 elseif ov == "blackwater" then return 116 end
  if faction == "Horde" then return 113 end
  if faction == nil and subzone == "Booty Bay" then return 116 end
  return nil
end

-- AHC.VisitInfo: how much of the auction house has been read at this house (items browsed or
-- opened), and when the newest read was.
function AHC.VisitInfo()
  local seen, n, newest = {}, 0, nil
  for _, t in ipairs({AHC.Visit.browse, AHC.Visit.exact}) do
    for id, r in pairs(t) do
      if not seen[id] then seen[id], n = true, n + 1 end
      if r.at and (newest == nil or r.at > newest) then newest = r.at end
    end
  end
  return {read = n, newest = newest}
end

-- Judge once after a burst of events (a browse arrives in many batches). The game hides Lua errors
-- by default, so a failure is printed rather than lost.
local pending = false
local expiry -- when the next judging for an expired ledge is due, nil without one
local judgeSoon

-- judgeAtExpiry judges again when the first listed ledge gets too old: nothing else may happen at the
-- auction house until then.
local function judgeAtExpiry(rows)
  local due
  for _, r in ipairs(rows) do
    if r.gone and (not due or r.gone < due) then due = r.gone end
  end
  if due == expiry then return end
  expiry = due
  if not due then return end
  C_Timer.After(math.max(due - time(), 1), function()
    if expiry ~= due then return end
    expiry = nil
    judgeSoon()
  end)
end

judgeSoon = function()
  if pending then return end
  pending = true
  C_Timer.After(0.2, function()
    pending = false
    local ok, err = pcall(function()
      prune(AHC.Visit, time())
      AHC.LastDeals = AHC.Judge(AHC_DATA, AHC.Visit.house, AHC.Visit, time())
      judgeAtExpiry(AHC.LastDeals)
      local info = AHC.VisitInfo()
      info.wants = AHC.FindWants and AHC.FindWants(AHC_DATA, AHC.Visit, time(), AHC.Held) or {}
      AHC.OnDeals(AHC.LastDeals, info)
    end)
    if not ok and print then print("AHC: " .. tostring(err)) end
  end)
end

-- The browse query being answered, nil until one is sent at this auction house. The client keeps its
-- result list and fires UPDATED again, without a query, when one item's line changes; that list can
-- be old, or the other auction house's. So only a query's own results count as a read:
-- {at = when it was sent, pending = no results yet, full = asks for everything, lines = the list as
-- last seen, by item key, ids = the items in it}.
local batch

AHC.JudgeSoon = judgeSoon

local function startBatch(full)
  batch = {at = time(), pending = true, full = full, lines = {}, ids = {}}
end

local function isFull(q)
  return type(q) == "table" and (q.searchString or "") == "" and next(q.filters or {}) == nil
    and next(q.itemClassFilters or {}) == nil and (q.minLevel or 0) == 0 and (q.maxLevel or 0) == 0
end

hooksecurefunc(C_AuctionHouse, "SendBrowseQuery", function(q) startBatch(isFull(q)) end)
for _, name in ipairs({"SearchForItemKeys", "SearchForFavorites"}) do
  pcall(hooksecurefunc, C_AuctionHouse, name, function() startBatch(false) end)
end

-- note records a line of the list and says whether it's new or changed.
local function note(r)
  local k = r.itemKey
  local key = ("%s:%s:%s:%s"):format(k.itemID, k.itemLevel or 0, k.itemSuffix or 0, k.battlePetSpeciesID or 0)
  local line = ("%s:%s"):format(r.minPrice or 0, r.totalQuantity or 0)
  local changed = batch.lines[key] ~= line
  batch.lines[key], batch.ids[k.itemID] = line, true
  return changed
end

-- addBrowse reads lines of the result list. With refresh (no new query) only changed lines are news,
-- and an opened item keeps its listings.
local function addBrowse(results, refresh)
  for _, r in ipairs(results or {}) do
    local id = r.itemKey and r.itemKey.itemID
    if id and (note(r) or not refresh) and not (refresh and AHC.Visit.exact[id]) then
      -- Newer news about the item than an earlier search: the browse stands until it's searched again.
      AHC.Visit.exact[id] = nil
      if (r.totalQuantity or 0) > 0 and (r.minPrice or 0) > 0 then
        AHC.Visit.browse[id] = {min = r.minPrice, qty = r.totalQuantity, at = time(), key = r.itemKey}
      else
        AHC.Visit.browse[id] = nil
      end
    end
  end
end

-- dropGone: once a full scan has every result, what was read before it and isn't in it is gone. An
-- empty one is a failed scan, not an empty auction house.
local function dropGone()
  if not batch.full or next(batch.ids) == nil or not C_AuctionHouse.HasFullBrowseResults() then return end
  batch.full = false
  for _, t in ipairs({AHC.Visit.browse, AHC.Visit.exact}) do
    for id, r in pairs(t) do
      if not batch.ids[id] and (r.at or 0) < batch.at then t[id] = nil end
    end
  end
  if AHC.OnFullScan then AHC.OnFullScan() end
end

local function readCommodity(id)
  local ls = {}
  for i = 1, C_AuctionHouse.GetNumCommoditySearchResults(id) or 0 do
    local r = C_AuctionHouse.GetCommoditySearchResultInfo(id, i)
    if r then ls[#ls + 1] = {unit = r.unitPrice or 0, count = r.quantity or 0,
      own = r.containsOwnerItem or (r.owners and r.owners[1] == "player") or nil} end
  end
  if #ls == 0 and AHC.AskAgain and AHC.AskAgain(id) then return end
  ls.at = time()
  AHC.Visit.exact[id] = ls
end

local function readItem(key)
  local id = key and key.itemID
  if not id then return end
  local ls = {}
  for i = 1, C_AuctionHouse.GetNumItemSearchResults(key) or 0 do
    local r = C_AuctionHouse.GetItemSearchResultInfo(key, i)
    local q, buyout = r and r.quantity or 0, r and r.buyoutAmount or 0
    -- Identical auctions share a line: q counts them, and the buyout is for each, not for all.
    if q > 0 then ls[#ls + 1] = {unit = buyout, count = q} end
  end
  if #ls == 0 and AHC.AskAgain and AHC.AskAgain(id) then return end
  ls.at = time()
  AHC.Visit.exact[id] = ls
end

local function detect()
  return AHC.DetectHouse(UnitFactionGroup and UnitFactionGroup("npc"), GetSubZoneText and GetSubZoneText(), override)
end

local frame = CreateFrame("Frame")
-- An event this client doesn't know throws; skip it rather than lose the whole file.
for _, e in ipairs({"AUCTION_HOUSE_SHOW", "AUCTION_HOUSE_CLOSED", "AUCTION_HOUSE_BROWSE_RESULTS_UPDATED",
  "AUCTION_HOUSE_BROWSE_RESULTS_ADDED", "COMMODITY_SEARCH_RESULTS_UPDATED", "COMMODITY_SEARCH_RESULTS_ADDED",
  "ITEM_SEARCH_RESULTS_UPDATED", "ITEM_SEARCH_RESULTS_ADDED"}) do
  pcall(frame.RegisterEvent, frame, e)
end
frame:SetScript("OnEvent", function(_, event, arg)
  if event == "AUCTION_HOUSE_SHOW" then
    batch = nil -- what the client still lists is from an earlier visit
    newVisit(detect())
    judgeSoon() -- show what's kept from earlier visits
  elseif event == "AUCTION_HOUSE_CLOSED" then
    override = nil
    batch = nil
    expiry = nil
    AHC.LastDeals = nil
    newVisit(nil)
  elseif not C_AuctionHouse then
    return
  elseif event == "AUCTION_HOUSE_BROWSE_RESULTS_UPDATED" then
    if not batch then return end
    local refresh = not batch.pending
    batch.pending = false
    addBrowse(C_AuctionHouse.GetBrowseResults(), refresh)
    dropGone()
    judgeSoon()
  elseif event == "AUCTION_HOUSE_BROWSE_RESULTS_ADDED" then
    if not batch or batch.pending then return end -- an earlier query's
    addBrowse(arg)
    dropGone()
    judgeSoon()
  elseif event == "COMMODITY_SEARCH_RESULTS_UPDATED" or event == "COMMODITY_SEARCH_RESULTS_ADDED" then
    readCommodity(arg)
    judgeSoon()
  elseif event == "ITEM_SEARCH_RESULTS_UPDATED" or event == "ITEM_SEARCH_RESULTS_ADDED" then
    readItem(arg)
    judgeSoon()
  end
end)

SLASH_AHC1 = "/ahc"
SlashCmdList.AHC = function(msg)
  local h = (msg or ""):lower():match("^%s*house%s+(%a+)")
  if h == "horde" or h == "blackwater" then
    override = h
    -- What was read so far belongs to this house: it joins the house's kept reads (newer wins).
    local cur, house = AHC.Visit, AHC.DetectHouse(nil, nil, override)
    newVisit(house)
    if cur ~= AHC.Visit then
      for _, k in ipairs({"browse", "exact"}) do
        for id, r in pairs(cur[k]) do
          local old = AHC.Visit.browse[id] or AHC.Visit.exact[id]
          if not old or (r.at or 0) >= (old.at or 0) then
            AHC.Visit.browse[id], AHC.Visit.exact[id] = nil, nil
            AHC.Visit[k][id] = r
          end
        end
      end
    end
    if print then print("AHC: deals judged for " .. h .. " until you close the auction house") end
    judgeSoon()
  elseif ({[""] = true, status = true})[(msg or ""):lower():match("^%s*(.-)%s*$")] then
    if print then print(AHC.Status()) end
  elseif print then
    print("AHC: /ahc (status) | /ahc house horde|blackwater")
  end
end

-- AHC.Status: one line on what the addon knows and has read, for /ahc.
function AHC.Status()
  if type(AHC_DATA) ~= "table" then return "AHC: no data (the AHC_Data addon); run ahc addon sync, then /reload" end
  local names = {[113] = "Horde", [116] = "Blackwater"}
  local h = AHC.Visit.house
  local limits = 0
  for _ in pairs(AHC_DATA.deals or {}) do limits = limits + 1 end
  local age = AHC_DATA.generated and math.floor((time() - AHC_DATA.generated) / 60) or -1
  return ("AHC: %s, data %d min old, limits for %d items; read %d items, %d bargains"):format(
    h and names[h] or "house unknown", age, limits, AHC.VisitInfo().read, #(AHC.LastDeals or {}))
end
