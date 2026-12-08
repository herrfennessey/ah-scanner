-- AHC deals window: the deals from the last read of the auction house, most profit first. Clicking
-- a row searches that item so you can buy it. Also keeps an "AHC Watch" Auctionator shopping list of
-- the items the NUC has limits for, to search between full scans.
AHC = AHC or {}

local CALLER = "AHC"
local ROWS = 10
local WIDTH, ROW_H = 560, 18
local HOUSES = {[113] = "Horde", [116] = "Blackwater"}

local F = CreateFrame("Frame", "AHCDealsFrame", UIParent, BackdropTemplateMixin and "BackdropTemplate" or nil)
AHC.DealsFrame = F
F:SetSize(WIDTH, 36 + ROWS * ROW_H)
F:SetPoint("CENTER", UIParent, "CENTER", 0, 120)
F:SetFrameStrata("HIGH")
F:SetClampedToScreen(true)
F:SetMovable(true)
F:EnableMouse(true)
F:RegisterForDrag("LeftButton")
F:SetScript("OnDragStart", function(self) self:StartMoving() end)
F:SetScript("OnDragStop", function(self) self:StopMovingOrSizing() end)
if F.SetBackdrop then
  F:SetBackdrop({bgFile = "Interface\\DialogFrame\\UI-DialogBox-Background",
    edgeFile = "Interface\\DialogFrame\\UI-DialogBox-Border", tile = true, tileSize = 32, edgeSize = 16,
    insets = {left = 4, right = 4, top = 4, bottom = 4}})
end
F.title = F:CreateFontString(nil, "OVERLAY", "GameFontNormal")
F.title:SetPoint("TOPLEFT", F, "TOPLEFT", 12, -10)
F.rows = {}

-- AHC.SearchItem searches one item: through Auctionator when it's there (by exact name, to buy from
-- its list), else the auction house's own item search, which also brings every listing for an
-- exact deal.
function AHC.SearchItem(name, id)
  local api = Auctionator and Auctionator.API and Auctionator.API.v1
  if api and api.MultiSearchExact and name then
    pcall(api.MultiSearchExact, CALLER, {name})
  elseif id and C_AuctionHouse and C_AuctionHouse.SendSearchQuery and C_AuctionHouse.MakeItemKey then
    pcall(C_AuctionHouse.SendSearchQuery, C_AuctionHouse.MakeItemKey(id), {}, true)
  end
end

for i = 1, ROWS do
  local b = CreateFrame("Button", nil, F)
  b:SetSize(WIDTH - 24, ROW_H)
  b:SetPoint("TOPLEFT", F, "TOPLEFT", 12, -14 - i * ROW_H)
  b:SetHighlightTexture("Interface\\QuestFrame\\UI-QuestTitleHighlight")
  b.text = b:CreateFontString(nil, "OVERLAY", "GameFontHighlightSmall")
  b.text:SetPoint("LEFT", b, "LEFT", 0, 0)
  b.text:SetJustifyH("LEFT")
  b:SetScript("OnClick", function(self) if self.id then AHC.SearchItem(self.name, self.id) end end)
  b:Hide()
  F.rows[i] = b
end
F:Hide()

local function header()
  local h = AHC.Visit and AHC.Visit.house
  if not h then return "AHC deals - house unknown: /ahc house horde|blackwater" end
  local where = HOUSES[h] or tostring(h)
  local sub = GetSubZoneText and GetSubZoneText()
  if h == 116 and sub and sub ~= "" then where = where .. " (" .. sub .. ")" end
  local age = AHC_DATA and AHC_DATA.generated and math.floor((time() - AHC_DATA.generated) / 60)
  return age and ("AHC deals - %s, data %d min old"):format(where, age) or ("AHC deals - " .. where)
end

-- AHC.ShowDeals shows the first ten deals. With none it says how many items were read
-- (info.read), so a scan never ends in silence; nothing read hides the window.
function AHC.ShowDeals(rows, info)
  rows = rows or {}
  local read = info and info.read or 0
  if #rows == 0 and read == 0 then
    F:Hide()
    return
  end
  F.title:SetText(header())
  for i, b in ipairs(F.rows) do
    local r = rows[i]
    if r then
      b.name, b.id = r.name, r.id
      b.text:SetText(AHC.DealLine(r))
      b:Show()
    elseif i == 1 then
      b.name, b.id = nil, nil
      b.text:SetText(("No bargains among %d items read"):format(read))
      b:Show()
    else
      b.name, b.id = nil, nil
      b:Hide()
    end
  end
  F:Show()
end
AHC.OnDeals = AHC.ShowDeals

-- AHC.WatchNames: the names of the items the NUC has deal limits for, sorted.
function AHC.WatchNames(data)
  local names = {}
  if type(data) == "table" and type(data.deals) == "table" then
    for _, d in pairs(data.deals) do
      if d.nm then names[#names + 1] = d.nm end
    end
  end
  table.sort(names)
  return names
end

local function makeWatchList()
  local api = Auctionator and Auctionator.API and Auctionator.API.v1
  if not (api and api.CreateShoppingList and api.ConvertToSearchString) then return end
  local names = AHC.WatchNames(AHC_DATA)
  if #names == 0 then return end
  local strs = {}
  for i, n in ipairs(names) do
    strs[i] = api.ConvertToSearchString(CALLER, {searchString = n, isExact = true})
  end
  api.CreateShoppingList(CALLER, "AHC Watch", strs)
end

local events = CreateFrame("Frame")
events:RegisterEvent("PLAYER_LOGIN")
events:RegisterEvent("AUCTION_HOUSE_CLOSED")
events:SetScript("OnEvent", function(_, event)
  if event == "AUCTION_HOUSE_CLOSED" then
    F:Hide()
  elseif event == "PLAYER_LOGIN" then
    pcall(makeWatchList)
  end
end)
