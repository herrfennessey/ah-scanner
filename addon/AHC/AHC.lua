-- AHC: one line on item tooltips, "AHC: Sell" or "AHC: Hold until HH:MM", from the NUC's data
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

local function hasLine(tip)
  local name = tip:GetName()
  if not name then return false end
  for i = 1, tip:NumLines() do
    local fs = _G[name .. "TextLeft" .. i]
    local text = fs and fs:GetText()
    if text and text:sub(1, 4) == "AHC:" then return true end
  end
  return false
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

local function annotate(tip, itemLink)
  if not tip or not itemLink or not AHC_DATA then return end
  local id = tonumber(itemLink:match("item:(%d+)"))
  if not id or not AHC_DATA.items or not AHC_DATA.items[id] or not inBags(id) then return end
  local name = itemName(itemLink)
  local verdict, untilT, house = AHC.Decide(AHC_DATA, id, time(), AHC.Bought(itemLink, name))
  local line = AHC.Line(verdict, untilT, house, function(t) return date("%H:%M", t) end)
  if line and not hasLine(tip) then
    tip:AddLine(line, 1, 0.82, 0)
    tip:Show()
  end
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
