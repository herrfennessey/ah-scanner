-- AHC: one line on item tooltips, "AHC: Sell, list at 4g99s" or "AHC: Hold until HH:MM", from the NUC's data
-- (Data.lua) and what you last paid (Journalator). The decision itself is AHC.Decide (Decide.lua).
AHC = AHC or {}

local CALLER = "AHC"

-- Journalator_Statistics keys purchases by Auctionator's DB key when it had a link, else by name,
-- per realm. Its supported API drops the purchase time, so read its statistics directly, guarded:
-- if Journalator is missing or changes, this returns nil and the line falls back to timing alone.
local function realmNames()
  if RegionalUniqueNamesEnabled and RegionalUniqueNamesEnabled() and Journalator.Utilities.GetRegionalRulesetName then
    return {Journalator.Utilities.GetRegionalRulesetName() or GetRealmName()}
  end
  local connected = GetAutoCompleteRealms and GetAutoCompleteRealms() or {}
  if #connected > 0 then return connected end
  return {GetNormalizedRealmName()}
end

local function newestBought(key, best)
  if not key then return best end
  for _, realm in ipairs(realmNames()) do
    local ok, data = pcall(Journalator.Statistics.GetByNormalizedRealmName, key, realm)
    local lb = ok and type(data) == "table" and data.lastBought
    if type(lb) == "table" and lb.value and lb.time and (not best or lb.time > best.time) then
      best = {price = lb.value, time = lb.time}
    end
  end
  return best
end

-- AHC.Bought returns {price = copper per unit, time = unix} of your last purchase, or nil.
function AHC.Bought(itemLink, itemName)
  if not (Journalator and Journalator.Statistics and Journalator.Statistics.GetByNormalizedRealmName) then
    return nil
  end
  local ok, result = pcall(function()
    local best
    if itemLink and Auctionator and Auctionator.Utilities and Auctionator.Utilities.DBKeyFromLink then
      Auctionator.Utilities.DBKeyFromLink(itemLink, function(keys)
        for _, k in ipairs(keys or {}) do best = newestBought(k, best) end
      end)
    end
    return newestBought(itemName, best)
  end)
  return ok and result or nil
end

-- hasLine: the tooltip already shows an AHC line starting with prefix (tooltips refresh and re-run
-- the hook, so each line is added once).
local function hasLine(tip, prefix)
  local name = tip:GetName()
  if not name then return false end
  for i = 1, tip:NumLines() do
    local fs = _G[name .. "TextLeft" .. i]
    local text = fs and fs:GetText()
    if text and text:sub(1, #prefix) == prefix then return true end
  end
  return false
end

local SELL_PREFIXES = {"AHC: Sell", "AHC: Hold", "AHC: List at", "AHC: Vendor it"}
local function hasSellLine(tip)
  for _, p in ipairs(SELL_PREFIXES) do
    if hasLine(tip, p) then return true end
  end
  return false
end

-- AHC.Held: how many of an item you have in your bags and bank.
function AHC.Held(id)
  local f = (C_Item and C_Item.GetItemCount) or GetItemCount
  return f and f(id, true) or 0
end

-- inBags counts the item in your bags (and bank): the line is for things you hold, not vendor,
-- loot or chat-link tooltips.
local function inBags(id)
  local f = (C_Item and C_Item.GetItemCount) or GetItemCount
  if not f then return true end -- no way to count: show the line rather than never
  return (f(id, true) or 0) > 0
end

local function itemName(itemLink)
  local name = C_Item and C_Item.GetItemInfo and C_Item.GetItemInfo(itemLink)
  if not name and GetItemInfo then name = GetItemInfo(itemLink) end
  return name
end

-- craftLine adds the profit of crafting a product now, on any of its tooltips (the profession
-- window, a link, your bags).
local function craftLine(tip, id)
  local line = AHC.CraftLine(AHC_DATA, id, time())
  if line and not hasLine(tip, "AHC: Craft now") and not hasLine(tip, "AHC: +") and not hasLine(tip, "AHC: -") then
    tip:AddLine(line, 1, 0.82, 0)
    return true
  end
  return false
end

-- wantLine adds what you still need of an item for your Tracker lists, on any of its tooltips.
local function wantLine(tip, id)
  local line = AHC.WantLine and AHC.WantLine(AHC_DATA, id, time(), AHC.Held)
  if line and not hasLine(tip, "AHC: Need ") then
    tip:AddLine(line, 0.5, 1, 0.5)
    return true
  end
  return false
end

local function annotate(tip, itemLink)
  if not tip or not itemLink or not AHC_DATA then return end
  local id = tonumber(itemLink:match("item:(%d+)"))
  if not id then return end
  local shown = false
  local known = (AHC_DATA.items and AHC_DATA.items[id]) or (AHC_DATA.prices and AHC_DATA.prices[id])
  -- A soulbound item can't be listed, whatever others of it sell for.
  if known and inBags(id) and not (ITEM_SOULBOUND and hasLine(tip, ITEM_SOULBOUND)) then
    local name = itemName(itemLink)
    local verdict, untilT, house = AHC.Decide(AHC_DATA, id, time(), AHC.Bought(itemLink, name))
    local price, priceHouse = AHC.Price(AHC_DATA, id, time(), house)
    local line = AHC.Line(verdict, untilT, house or priceHouse, function(t) return date("%H:%M", t) end, price)
    if line and not hasSellLine(tip) then
      tip:AddLine(line, 1, 0.82, 0)
      shown = true
    end
  end
  if craftLine(tip, id) then shown = true end
  if wantLine(tip, id) then shown = true end
  if shown then tip:Show() end
end

-- Auctionator already dispatches item tooltips on this client (Journalator hooks it the same way);
-- without Auctionator, fall back to the game's own item tooltip hooks.
if Auctionator and Auctionator.Tooltip and Auctionator.Tooltip.ShowTipWithPricingDBKey then
  -- Called once Auctionator has resolved the item, before it re-shows the tooltip.
  hooksecurefunc(Auctionator.Tooltip, "ShowTipWithPricingDBKey", function(tip, _, itemLink) annotate(tip, itemLink) end)
elseif TooltipDataProcessor and Enum and Enum.TooltipDataType then
  TooltipDataProcessor.AddTooltipPostCall(Enum.TooltipDataType.Item, function(tip)
    if tip.GetItem then annotate(tip, select(2, tip:GetItem())) end
  end)
else
  GameTooltip:HookScript("OnTooltipSetItem", function(tip) annotate(tip, select(2, tip:GetItem())) end)
end
