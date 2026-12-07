-- AHC scan: reads what the auction house shows and hands the deals in it to AHC.OnDeals. WoW Forever
-- has the modern auction house (C_AuctionHouse) without ReplicateItems: Auctionator's full scan is
-- a browse, which gives each item's cheapest price and total units only (leads); opening an item
-- (a commodity or item search) gives every listing (exact deals).
AHC = AHC or {}
AHC.OnDeals = AHC.OnDeals or function() end

local override -- "horde" | "blackwater" from /ahc house, until the AH closes

local function newVisit(house)
  AHC.Visit = {house = house, exact = {}, browse = {}}
end
newVisit(nil)

-- AHC.DetectHouse: the faction's own auctioneer says "Horde"; Blackwater's (Booty Bay) says nothing.
function AHC.DetectHouse(faction, subzone, ov)
  if ov == "horde" then return 113 elseif ov == "blackwater" then return 116 end
  if faction == "Horde" then return 113 end
  if faction == nil and subzone == "Booty Bay" then return 116 end
  return nil
end

-- Judge once after a burst of events (a browse arrives in many batches).
local pending = false
local function judgeSoon()
  if pending then return end
  pending = true
  C_Timer.After(0.2, function()
    pending = false
    local ok, err = pcall(AHC.OnDeals, AHC.Judge(AHC_DATA, AHC.Visit.house, AHC.Visit, time()))
    if not ok and print then print("AHC: " .. tostring(err)) end
  end)
end

local function addBrowse(results)
  for _, r in ipairs(results or {}) do
    local id = r.itemKey and r.itemKey.itemID
    if id then
      -- Newer news about the item than an earlier search: the browse stands until it's searched again.
      AHC.Visit.exact[id] = nil
      if (r.totalQuantity or 0) > 0 and (r.minPrice or 0) > 0 then
        AHC.Visit.browse[id] = {min = r.minPrice, qty = r.totalQuantity}
      else
        AHC.Visit.browse[id] = nil
      end
    end
  end
end

local function readCommodity(id)
  local ls = {}
  for i = 1, C_AuctionHouse.GetNumCommoditySearchResults(id) or 0 do
    local r = C_AuctionHouse.GetCommoditySearchResultInfo(id, i)
    if r then ls[#ls + 1] = {unit = r.unitPrice or 0, count = r.quantity or 0} end
  end
  AHC.Visit.exact[id] = ls
end

local function readItem(key)
  local id = key and key.itemID
  if not id then return end
  local ls = {}
  for i = 1, C_AuctionHouse.GetNumItemSearchResults(key) or 0 do
    local r = C_AuctionHouse.GetItemSearchResultInfo(key, i)
    local q, buyout = r and r.quantity or 0, r and r.buyoutAmount or 0
    if q > 0 then ls[#ls + 1] = {unit = buyout > 0 and buyout / q or 0, count = q} end
  end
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
    newVisit(detect())
  elseif event == "AUCTION_HOUSE_CLOSED" then
    override = nil
    newVisit(nil)
  elseif not C_AuctionHouse then
    return
  elseif event == "AUCTION_HOUSE_BROWSE_RESULTS_UPDATED" then
    addBrowse(C_AuctionHouse.GetBrowseResults())
    judgeSoon()
  elseif event == "AUCTION_HOUSE_BROWSE_RESULTS_ADDED" then
    addBrowse(arg)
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
    AHC.Visit.house = AHC.DetectHouse(nil, nil, override)
    if print then print("AHC: deals judged for " .. h .. " until you close the auction house") end
    judgeSoon()
  elseif print then
    print("AHC: /ahc house horde|blackwater")
  end
end
