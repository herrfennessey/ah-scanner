-- AHC deals: the deals from this visit's reads of the auction house, most profit first, in an "AHC"
-- auction house tab after Auctionator's (through its LibAHTab), or a small window without it.
-- What your Tracker lists still need comes first. Clicking a row searches that item so you can buy it.
-- Also keeps two Auctionator shopping lists: "AHC Shopping", what those lists need, and "AHC Watch",
-- the items the NUC has deal limits for, to search between full scans.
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

local shown = {rows = {}, all = {}, buy = 0, info = {read = 0}} -- the last deals (all: with the wants before
-- them, buy: how many of those to buy now), kept for the tab across tab switches
local renderTab                               -- set once the tab exists

-- AHC.ShowDeals shows the deals in the tab, or without it the first ten in the window. With none it
-- says how many items were read (info.read), so a scan never ends in silence.
function AHC.ShowDeals(rows, info)
  rows = rows or {}
  local wants = info and info.wants or {}
  shown = {rows = rows, all = {}, buy = AHC.Buyable and AHC.Buyable(wants) or 0, info = info or {read = 0}}
  for _, t in ipairs({wants, rows}) do
    for _, r in ipairs(t) do shown.all[#shown.all + 1] = r end
  end
  if renderTab then
    F:Hide()
    renderTab()
    return
  end
  local read = info and info.read or 0
  -- The window has room for ten: of the wants, only what to buy now.
  local lines = {}
  for _, r in ipairs(shown.all) do
    if not r.want or r.state == "buy" then lines[#lines + 1] = r end
  end
  if #lines == 0 and read == 0 then
    F:Hide()
    return
  end
  F.title:SetText(header())
  for i, b in ipairs(F.rows) do
    local r = lines[i]
    if r then
      b.name, b.id = r.name, r.id
      b.text:SetText(r.want and AHC.WantRow(r) or AHC.DealLine(r))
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

-- makeList replaces an Auctionator shopping list with these names. Without any, a list from an
-- earlier login is emptied, but none is made.
local function makeList(name, names)
  local api = Auctionator and Auctionator.API and Auctionator.API.v1
  if not (api and api.CreateShoppingList and api.ConvertToSearchString) then return end
  if #names == 0 and not (api.GetShoppingListItems and pcall(api.GetShoppingListItems, CALLER, name)) then return end
  local strs = {}
  for i, n in ipairs(names) do
    strs[i] = api.ConvertToSearchString(CALLER, {searchString = n, isExact = true})
  end
  api.CreateShoppingList(CALLER, name, strs)
end

-- The tab ------------------------------------------------------------------------------------

local TAB_ID = "AHC"
local ROW_H = 20
-- Columns from the right; the item name takes what's left.
local COLS = {
  {key = "profit", title = "Profit", width = 110},
  {key = "resell", title = "Resell", width = 190},
  {key = "limit", title = "Buy up to", width = 100},
  {key = "price", title = "Price", width = 100},
  {key = "qty", title = "Quantity", width = 80},
}

-- AHC.Coins: gold with coin icons where the game draws them, else as text.
function AHC.Coins(v)
  if GetMoneyString then return GetMoneyString(v, true) end
  return AHC.Money(v)
end

local WANT = {buy = "Buy now", wait = "Wait", unknown = "No usual price", unseen = "Not seen yet"}

-- wantCells: the same columns for something your Tracker lists need.
local function wantCells(r)
  return {
    item = r.name,
    qty = r.lead and "open item" or r.units and ("%d of %d"):format(r.units, r.left) or ("need %d"):format(r.left),
    price = r.price and AHC.Coins(r.price) or "-",
    limit = r.limit > 0 and AHC.Coins(r.limit) or "-",
    resell = "for " .. r.list,
    profit = WANT[r.state],
  }
end

-- AHC.DealCells: the text of each column for one deal, or one thing you need.
function AHC.DealCells(r)
  if r.want then return wantCells(r) end
  local play = (r.play or ""):gsub("_", " ")
  local resell = ("%s on %s"):format(AHC.Coins(r.sell), HOUSES[r.sellHouse] or tostring(r.sellHouse))
  if play ~= "" then resell = resell .. ", " .. play end
  if r.ledge and r.hours then resell = resell .. (", ~%d h"):format(r.hours) end
  return {
    item = r.name or ("#" .. tostring(r.id)),
    qty = r.lead and "open item" or r.ledge and ("all %d"):format(r.units) or tostring(r.units),
    price = AHC.Coins(r.price),
    limit = AHC.Coins(r.limit),
    resell = resell,
    profit = (r.lead and "up to +" or "+") .. AHC.Coins(r.profit),
  }
end

-- columns lays out one row (or the header) of column texts on a frame, once.
local function columns(f, font)
  if f.cells then return f.cells end
  local c, right = {}, nil
  for _, col in ipairs(COLS) do
    local fs = f:CreateFontString(nil, "OVERLAY", font)
    fs:SetJustifyH("RIGHT")
    fs:SetWidth(col.width)
    fs:SetWordWrap(false)
    if right then
      fs:SetPoint("RIGHT", right, "LEFT", -8, 0)
    else
      fs:SetPoint("RIGHT", f, "RIGHT", -6, 0)
    end
    c[col.key], right = fs, fs
  end
  local item = f:CreateFontString(nil, "OVERLAY", font)
  item:SetJustifyH("LEFT")
  item:SetPoint("LEFT", f, "LEFT", 26, 0)
  item:SetPoint("RIGHT", right, "LEFT", -8, 0)
  item:SetWordWrap(false)
  c.item = item
  f.cells = c
  return c
end

local function qualityName(id, name)
  local q = GetItemInfo and select(3, GetItemInfo(id))
  local c = q and ITEM_QUALITY_COLORS and ITEM_QUALITY_COLORS[q]
  return c and c.hex and (c.hex .. name .. "|r") or name
end

local function initRow(b, r)
  local c = columns(b, "GameFontHighlight")
  if not b.icon then
    b.icon = b:CreateTexture(nil, "ARTWORK")
    b.icon:SetSize(16, 16)
    b.icon:SetPoint("LEFT", b, "LEFT", 4, 0)
    b:SetHighlightTexture("Interface\\QuestFrame\\UI-QuestTitleHighlight", "ADD")
    b:SetScript("OnClick", function(self) if self.deal then AHC.SearchItem(self.deal.name, self.deal.id) end end)
    b:SetScript("OnEnter", function(self)
      if self.deal and GameTooltip then
        GameTooltip:SetOwner(self, "ANCHOR_RIGHT")
        GameTooltip:SetItemByID(self.deal.id)
        GameTooltip:Show()
      end
    end)
    b:SetScript("OnLeave", function() if GameTooltip then GameTooltip:Hide() end end)
  end
  b.deal = r
  local icon = C_Item and C_Item.GetItemIconByID and C_Item.GetItemIconByID(r.id)
  b.icon:SetTexture(icon)
  local texts = AHC.DealCells(r)
  for k, fs in pairs(c) do
    fs:SetText(k == "item" and qualityName(r.id, texts.item) or texts[k])
  end
  -- A lead is only the cheapest price: dimmed until the item is opened.
  -- So is what you need but shouldn't buy yet.
  b:SetAlpha(r.want and r.state ~= "buy" and 0.5 or r.lead and 0.7 or 1)
end

local function statusText()
  local h = AHC.Visit and AHC.Visit.house
  local where = h and (HOUSES[h] or tostring(h)) or "house unknown (/ahc house horde|blackwater)"
  local age = AHC_DATA and AHC_DATA.generated and math.floor((time() - AHC_DATA.generated) / 60)
  local parts = {where}
  if age then parts[#parts + 1] = ("data %d min old"):format(age) end
  local read = ("%d items read"):format(shown.info.read or 0)
  if shown.info.newest then read = read .. (" %d min ago"):format(math.floor((time() - shown.info.newest) / 60)) end
  parts[#parts + 1] = read
  parts[#parts + 1] = AHC.OpenStatus and AHC.OpenStatus() or nil
  if shown.buy > 0 then parts[#parts + 1] = ("%d to buy for your lists"):format(shown.buy) end
  parts[#parts + 1] = #shown.rows == 1 and "1 bargain" or ("%d bargains"):format(#shown.rows)
  return table.concat(parts, ", ")
end

local function emptyText()
  if #shown.all > 0 then return nil end
  if (shown.info.read or 0) == 0 then return "Run Auctionator's full scan, or search, to find bargains" end
  return ("No bargains among %d items read"):format(shown.info.read)
end

local function buildTab(lib)
  local T = CreateFrame("Frame", "AHCDealsTab", AuctionHouseFrame)
  T:SetPoint("TOP")
  T:SetPoint("LEFT", 4, 0)
  T:SetPoint("BOTTOMRIGHT", AuctionHouseFrame, "BOTTOMRIGHT", -4, 27)

  T.status = T:CreateFontString(nil, "OVERLAY", "GameFontNormal")
  T.status:SetPoint("TOPLEFT", T, "TOPLEFT", 70, -36) -- clear of the portrait in the corner

  local ok, inset = pcall(CreateFrame, "Frame", nil, T, "InsetFrameTemplate")
  if not ok then inset = CreateFrame("Frame", nil, T) end
  inset:SetPoint("TOPLEFT", T, "TOPLEFT", 4, -84)
  inset:SetPoint("BOTTOMRIGHT", T, "BOTTOMRIGHT", -4, 2)
  T.inset = inset

  T.box = CreateFrame("Frame", nil, inset, "WowScrollBoxList")
  T.box:SetPoint("TOPLEFT", inset, "TOPLEFT", 4, -4)
  T.box:SetPoint("BOTTOMRIGHT", inset, "BOTTOMRIGHT", -24, 4)
  T.bar = CreateFrame("EventFrame", nil, inset, "WowTrimScrollBar")
  T.bar:SetPoint("TOPLEFT", T.box, "TOPRIGHT", 4, 0)
  T.bar:SetPoint("BOTTOMLEFT", T.box, "BOTTOMRIGHT", 4, 0)
  local view = CreateScrollBoxListLinearView(0, 0, 0, 0)
  view:SetElementExtent(ROW_H)
  view:SetElementInitializer("Button", initRow)
  ScrollUtil.InitScrollBoxListWithScrollBar(T.box, T.bar, view)

  local header = CreateFrame("Frame", nil, T)
  header:SetHeight(18)
  header:SetPoint("BOTTOMLEFT", inset, "TOPLEFT", 4, 2)
  header:SetPoint("BOTTOMRIGHT", T.box, "TOPRIGHT", 0, 6)
  local hc = columns(header, "GameFontNormalSmall")
  hc.item:SetText("Item")
  for _, col in ipairs(COLS) do hc[col.key]:SetText(col.title) end

  T.empty = inset:CreateFontString(nil, "OVERLAY", "GameFontDisable")
  T.empty:SetPoint("CENTER", inset, "CENTER")

  local button
  renderTab = function()
    T.status:SetText(statusText())
    T.box:SetDataProvider(CreateDataProvider(shown.all), true)
    local e = emptyText()
    T.empty:SetText(e or "")
    if e then T.empty:Show() else T.empty:Hide() end
    if button then
      local n = #shown.rows + shown.buy
      button:SetText(n > 0 and ("AHC (%d)"):format(n) or "AHC")
      if PanelTemplates_TabResize then PanelTemplates_TabResize(button, 20, nil, 70) end
    end
  end
  T:SetScript("OnShow", renderTab)
  lib:CreateTab(TAB_ID, T, "AHC", "AHC Deals")
  button = lib:GetButton(TAB_ID)
  AHC.Tab = T
  renderTab()
end

-- makeTab adds the tab once the auction house is up and, with Auctionator, after its tabs (it makes
-- them as the auction house shows, sometimes a frame later). true: done or never possible.
local function makeTab()
  if AHC.Tab then return true end
  local lib = LibStub and LibStub("LibAHTab-1-0", true)
  if not lib then return true end -- no Auctionator: the window it is
  if not AuctionHouseFrame then return false end
  if Auctionator and not AuctionatorAHTabsContainer then return false end
  if lib:DoesIDExist(TAB_ID) then return true end
  buildTab(lib)
  return true
end

local tries = 0
local function tryTab()
  local ok, done = pcall(makeTab)
  if not ok then
    if print then print("AHC: tab: " .. tostring(done)) end
  elseif not done and tries < 50 then
    tries = tries + 1
    C_Timer.After(0.1, tryTab)
  end
end

local events = CreateFrame("Frame")
events:RegisterEvent("PLAYER_LOGIN")
events:RegisterEvent("AUCTION_HOUSE_SHOW")
events:RegisterEvent("AUCTION_HOUSE_CLOSED")
events:SetScript("OnEvent", function(_, event)
  if event == "AUCTION_HOUSE_CLOSED" then
    F:Hide()
    shown = {rows = {}, all = {}, buy = 0, info = {read = 0}}
    if renderTab then renderTab() end
  elseif event == "AUCTION_HOUSE_SHOW" then
    tries = 0
    tryTab()
  elseif event == "PLAYER_LOGIN" then
    local watch = AHC.WatchNames(AHC_DATA)
    if #watch > 0 then pcall(makeList, "AHC Watch", watch) end
    -- No data at all (a failed load) says nothing about the lists: leave the last one.
    if AHC.WantNames and type(AHC_DATA) == "table" then pcall(makeList, "AHC Shopping", AHC.WantNames(AHC_DATA, AHC.Held)) end
  end
end)
