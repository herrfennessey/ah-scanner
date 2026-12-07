-- AHC scan: reads what the auction house shows (an Auctionator full scan, a shopping list, a plain
-- search) and hands the deals in it to AHC.OnDeals. Classic AH API: GetAuctionItemInfo("list", i).
AHC = AHC or {}
AHC.OnDeals = AHC.OnDeals or function() end

local BATCH = 500 -- rows read per frame: a full scan has tens of thousands
local COUNT, BUYOUT, ITEMID = 3, 10, 17

local override -- "horde" | "blackwater" from /ahc house, until the AH closes
local query, page, qname = 0, 0, "" -- the last QueryAuctionItems: page 0 starts a new query

local function newVisit(house)
  -- items[id] = {query = n, pages = {[page] = listings}}; listings = flattened for FindDeals.
  AHC.Visit = {house = house, items = {}, listings = {}}
end
newVisit(nil)

-- AHC.DetectHouse: the faction's own auctioneer says "Horde"; Blackwater's (Booty Bay) says nothing.
function AHC.DetectHouse(faction, subzone, ov)
  if ov == "horde" then return 113 elseif ov == "blackwater" then return 116 end
  if faction == "Horde" then return 113 end
  if faction == nil and subzone == "Booty Bay" then return 116 end
  return nil
end

local function flatten(it)
  local out = {}
  for _, ls in pairs(it.pages) do
    for _, l in ipairs(ls) do out[#out + 1] = l end
  end
  return out
end

local reading, again = false, false

-- AHC.ReadList reads the shown results over several frames, then calls onDone (AHC.OnDeals by
-- default) with the deals among everything seen on this visit.
function AHC.ReadList(onDone)
  if reading then again = true; return end
  reading = true
  local n = GetNumAuctionItems("list") or 0
  local q, p, name = query, page, qname
  local seen = {}
  local i = 1
  local function step()
    local last = math.min(i + BATCH - 1, n)
    for k = i, last do
      local info = {GetAuctionItemInfo("list", k)}
      local id, count, buyout = info[ITEMID], info[COUNT] or 0, info[BUYOUT] or 0
      if id then
        local t = seen[id]
        if not t then t = {}; seen[id] = t end
        t[#t + 1] = {unit = (count > 0 and buyout > 0) and buyout / count or 0, count = count}
      end
    end
    i = last + 1
    if i <= n then
      C_Timer.After(0, step)
      return
    end
    local v = AHC.Visit
    for id, t in pairs(seen) do
      local it = v.items[id]
      if not it or it.query ~= q then
        it = {query = q, pages = {}}
        v.items[id] = it
      end
      it.pages[p] = t
      v.listings[id] = flatten(it)
    end
    -- Gone: an item this page held before but not now, and an item searched by name and not found.
    for id, it in pairs(v.items) do
      if not seen[id] and it.query == q and it.pages[p] then
        it.pages[p] = nil
        v.listings[id] = flatten(it)
      end
    end
    if p == 0 and name ~= "" and AHC_DATA and type(AHC_DATA.deals) == "table" then
      for id, d in pairs(AHC_DATA.deals) do
        if not seen[id] and d.nm and d.nm:lower() == name then
          v.items[id] = {query = q, pages = {}}
          v.listings[id] = nil
        end
      end
    end
    reading = false
    local ok, err = pcall(onDone or AHC.OnDeals, AHC.FindDeals(AHC_DATA, v.house, v.listings, time()))
    if not ok and print then print("AHC: " .. tostring(err)) end
    if again then
      again = false
      AHC.ReadList(onDone)
    end
  end
  step()
end

if QueryAuctionItems and hooksecurefunc then
  hooksecurefunc("QueryAuctionItems", function(text, _, _, pg)
    page = pg or 0
    if page == 0 then query = query + 1 end
    qname = type(text) == "string" and text:gsub('"', ""):lower() or ""
  end)
end

local function detect()
  return AHC.DetectHouse(UnitFactionGroup and UnitFactionGroup("npc"), GetSubZoneText and GetSubZoneText(), override)
end

local frame = CreateFrame("Frame")
frame:RegisterEvent("AUCTION_HOUSE_SHOW")
frame:RegisterEvent("AUCTION_HOUSE_CLOSED")
frame:RegisterEvent("AUCTION_ITEM_LIST_UPDATE")
frame:SetScript("OnEvent", function(_, event)
  if event == "AUCTION_HOUSE_SHOW" then
    newVisit(detect())
  elseif event == "AUCTION_HOUSE_CLOSED" then
    override = nil
    newVisit(nil)
  elseif event == "AUCTION_ITEM_LIST_UPDATE" then
    AHC.ReadList()
  end
end)

-- After an Auctionator full scan or search, read again (the event may have come before it finished).
if Auctionator and Auctionator.API and Auctionator.API.v1 and Auctionator.API.v1.RegisterForDBUpdate then
  pcall(Auctionator.API.v1.RegisterForDBUpdate, "AHC", function() AHC.ReadList() end)
end

SLASH_AHC1 = "/ahc"
SlashCmdList.AHC = function(msg)
  local h = (msg or ""):lower():match("^%s*house%s+(%a+)")
  if h == "horde" or h == "blackwater" then
    override = h
    AHC.Visit.house = AHC.DetectHouse(nil, nil, override)
    if print then print("AHC: deals judged for " .. h .. " until you close the auction house") end
  elseif print then
    print("AHC: /ahc house horde|blackwater")
  end
end
