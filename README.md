# ah-scanner (`ahc`)

A private price and sell-through history for the WoW Forever **EU PvP Horde and Blackwater**
auction houses, built from Blizzard's API. The web UI opens on **Flips**: trades sized to the
gold you have (a slider, default 40g) and how often you trade (casual by default), most expected
profit first.

| Column | Meaning |
|--------|---------|
| Buy from, Sell at | the houses: Horde, or Neutral (Blackwater) |
| Buy at | how many to buy, up to what price each |
| List at | the price to post at, and the listing length |
| Profit | expected profit (below) |
| Play | what to do once it's posted: hold, check in or camp |
| Cancel if position > | check in: relist when more units than this sell before yours (cheaper, or for trade goods listed later at your price); camp: when undercut; hold: never |

Three routes: buy underpriced listings and relist them in the same house; buy on Neutral and
sell on Horde; or buy on Horde and sell on Neutral.

Horde → Neutral is judged on Neutral's own buyers when their purchases are on record: its sales
speed and trend, what they lately paid, and the purchases at or above the price (2 in the last
12 hours, sized to them). Neutral shoppers often pay well over either home price for cheap goods
(Coarse Thread ~89c there against 12c at both homes), so neither home price caps it, but it must
double the money if all sells (about 2.35x after the 15% cut): in the backtest these flips lost
at under 1.6x and returned 93%+ at 3x and more. When Neutral's sales aren't tracked (a
price_only house) it falls back to selling to Alliance players for less than they pay at home
(only for items the Alliance buys several times a day), never above the dearer of the Horde and
Alliance prices.

### Styles and plays

| Play | What you do | Listing | Window |
|------|-------------|---------|--------|
| **hold** | post and leave it, even when undercut: commodities sell the cheaper listings first, then yours | 24h | 1 day |
| **check in** | look every ~5 h; relist when the queue cheaper than yours is longer than buyers take before your listing runs out | 24h | 1 day |
| **camp** | check hourly, relist whenever undercut; the only play for swinging or sliding prices | 8h | 12 h |

The check-in queue is the units buyers take a day near the floor times the hours left on the
listing (19 at the first visit): `RelistQueue` in `internal/report/flips.go`. The page shows it
for the first visit; it shrinks as the listing runs down.

| Style | Visits | Plays | Gold per flip | Min return | Sells on |
|-------|--------|-------|---------------|------------|----------|
| active | about hourly | hold, check in, camp | 50% | 20% | Horde, Neutral |
| casual (default) | 4–5 times a day | hold, check in | 40% | 20% | Horde, Neutral |
| away | once or twice a day | hold | 30% | 25% | Horde only |

Each item is planned with every play the style allows and the one with the most expected profit
is kept (a camp's counted at 80%: that's what camping delivered in the backtest, against ~99% for
holds), so active always sees at least what casual does, and casual what away does (a test
checks this over random markets). Old names still work: `regular` and the risk levels
`high`/`medium`/`low` map to active, casual and away.

### How a flip is judged

On what buyers do, not what sellers ask:

- The resale is capped at the **median price paid** over the last 24 hours, so a market value
  left over from before a crash can't make a dump look like a bargain. It's also capped at the
  7-day market value, except on Neutral → Horde when the price isn't falling: a market that
  moved up sells at what buyers pay now (in the backtest the same for relists lost money).
- **Busy trade goods, Neutral → Horde** (50+ purchases on Horde in 24 hours): capped at the median
  paid per unit over the last **3 hours** instead (5+ purchases), so a jump shows sooner and a drop
  does too. A slipping asking price still marks it down, and one falling over 10% a day keeps the
  24-hour rule. The return asked for is the usual one: 10% earned less than 20% with half the demand
  (`research/quickflip.py`). The addon's live deals keep the 24-hour price.
- **Asking price, active only, trade goods Neutral → Horde:** up to **10%** over the price the flip
  was judged at, but never over the cheapest listing, and not in a slide. What to buy, how many
  and the expected profit don't change. Posting at the cheapest price however high lost money when
  left up: often nobody pays it.
- **Trade goods match the cheapest listing**, on every route; everything else goes 1c under it. On
  the commodity AH the newest listing at a price sells first (99.8% of 25,387 Horde sales with an
  older listing at the same price). So anyone who matches you later is ahead of you.
- At least **2 purchases at or above the resale price** in the last 12 hours. The amount bought
  must fit the purchases at or above that price over the last 2 days, and your units plus
  everything listed within 10% of your price must sell within the play's window.
- **Sliding markets:** an asking price falling over 10% a day (the median ask, by Theil-Sen, so
  one dump can't trigger it), or a resale more than 15% under market value, is left to camping.
- **Sell chance** and **undercut chance** are measured per item from listings that were the
  cheapest when posted (`auction.front`): the share that sold within one round of the play (a
  hold's 24 hours, or until the next visit), and the share that a cheaper listing undercut in
  that time while still up. Items with few such listings lean on the house average.

**Expected profit** weighs the play's rounds by those chances. Looking is free: a round that
doesn't sell costs a relist (the deposit, and a typical undercut of about 3%) only when it was
undercut, or the deposit when the listing ran out; holds never relist. Stock still unsold at the
end of the window is valued at what buyers are paying then. It's never shown above the profit if
everything sells (which counts one lost deposit). Deposits scale with the listing
length: 5%, 20% and 60% of the vendor price for 2, 8 and 24 hours, 1s minimum per auction, and
5× on Neutral (`deposit_factor`), so a 24-hour Neutral listing costs 3× the item's vendor
price (from 179 Journalator postings). The deposit comes back when the item sells. Each play is
charged for the listing it posts (24 h for hold and check-in, 8 h for camp). The cut is 5% on
faction houses and 15% on Neutral.

Flips are ranked by expected profit, not profit per day: gold sitting idle isn't the limit, and
the chance it sells is already weighed in. **Going fast** marks underpriced listings of the kind
most likely to be gone within the hour (about half are). The page updates itself after every
scan: new flips get a badge, a toast appears and the tab title shows the count.

A plan never asks you to move more than 500 units in one trip (`max_units` on `/api/flips` and
the MCP `flips` tool asks for fewer). A capped plan keeps whole lots, never trimmed (a lot's price
and proof were judged at its full size), and picks them by expected profit per unit, so bulky
cheap goods drop out before scarce valuable ones.

**Minimum profit** (a box on the Flips page, `min_profit` in gold on `/api/flips` and the MCP
tool) hides flips expected to make less, 1g by default. It never goes under the planner's own floor,
10s, which is also what `ahc backtest` scores; flips under the minimum are counted as "Too
small", not "Needs more gold".

What a scan can see: a commodity listing that loses units, or vanishes with nothing cheaper
left, was bought (commodities fill cheapest first). Vanished gear may have been cancelled, so it
counts only if no cheaper copy outlasted it and no identical copy at the same price appeared in
its place. Anything listed and bought within one scan interval is never seen, so demand is, if
anything, undercounted.

### Backtest and local preview

`ahc backtest -days 4` replays the planner at every past scan, with the inputs as they were then,
and scores each flip per style and play: the resale fills only from buyers who really paid at
least its price afterwards, and is played as planned (a hold left alone; a check-in relisted under
the cheapest when the recorded queue cheaper than it is too long; a camp relisted whenever
undercut; never under cost). Unsold stock is valued at the floor when the window ends. `-queue 0.5`
or `-queue 2` scales the check-in queue to test the rule. `-csv` lists every trade.

The inputs as they were then come from `flip_history`: the collector keeps each scan's flip
inputs (compressed, `flip_history_days`), so a backtest replays exactly what the planner saw and
mostly just plans and scores. Planning times with nothing stored are rebuilt from the auction
history on every core and saved for next time. Stored inputs carry a format version
(`report.InputsVersion`, bumped whenever their computation changes) and other versions are
rebuilt; `-inputs rebuild` rebuilds everything.

To look at the UI without deploying, run it on a copy of the database: point a config's
`data_dir` at the copy and run `ahc serve -rebuild`. `-rebuild` recomputes the flips from the
copy first (the collector normally does that after each scan), using the houses stored in it.

Each item page has a **price distribution**: units listed at each price above the axis, units
bought over the last 48 hours below it, market value and the median paid marked, and the cost of
buying everything up to any price on hover.

**Upgrades** (preview, druids and Protection paladins for now) loads a character from the armory (first and last name,
e.g. Sine Wave) and ranks every item listed now on Horde and Blackwater that beats what it
wears, by stat gain per gold (or, with **Buy once**, biggest gain first and nothing more than 10
levels below). Pick a **spec** (and for Feral and Protection the **content**: questing, dungeon, boss); the weights are
worked out per character from its armory sheet and its real talents (both dual-spec groups come
back from the armory, whichever is active), and the page explains each one:

- **Feral (cat)**, in attack power: a steady-state cat DPS model (`internal/upgrade/feral.go`:
  energy, combo points, Omen of Clarity, Rake/Rip/Bite, the attack table by level difference),
  weights as finite differences. Ability ranks are from `wowsims/forever`; Natural Instinct's
  crit bonus and Ferocity on Rake follow their tooltips. Stamina is your own choice (1 by default).
- **Restoration**, in healing power, with the profile picked by level (`internal/upgrade/resto.go`).
  *Levelling dungeons* value gear by the drinking it saves per pull: a pull needs a fixed amount of
  healing, a better sheet heals it in fewer casts or gets more mana back during the pull, the walk
  and the drink. *Dungeons at 60* expect drinking between pulls and value the healing a pull gets
  out of you: min(casts there's time for, casts the mana pays for) over pulls of 30 s to 3 min, so
  mana stats count once a pull runs the bar dry. The cast mix is Rejuvenation, Regrowth and
  Swiftmend, with Wild Growth only on Clearcasting. Heals, talents, Bloom, Spirit regen and
  Innervate follow the Forever client's spell tables and the combat-log evidence in
  [`wowsims/forever`](https://github.com/wowsims/forever) (`docs/evidence/` EV-0020, 0114, 0253,
  0274); water by level from the Forever item tooltips; base mana from the client's `basemp` table.
  Pull lengths, casts a minute and overheal are stated assumptions on each profile.

- **Protection (paladin)**, in spell power (`internal/upgrade/prot.go`): damage and survival
  together, `ln(DPS) + Survival × ln(seconds to live)`. **Survival** is how much 1% longer alive is
  worth in % damage: 1 in dungeons and on bosses, 0.5 questing, editable on the page. Damage is
  white hits, Seal and Judgement of Fury, Consecration as far as mana lasts, Holy Strike, Holy
  Shield and Retribution Aura on 3 (questing), 4 (dungeon) or 1 (boss) mobs, with Blessing of Wisdom
  up; Champion of the Light's spell power from Intellect counts too (EV-0266). Survival is health,
  armor, avoidance, block and Seal of Fury's absorb against a normal creature's damage by level.
  Spell ranks and coefficients are the game files' after the 2026-12-05 hotfix (`wowsims/forever`
  EV-0262, 0189, 0045, 0245), which levelling guides from before it overstate; Holy Strike's weapon
  percent also scales its spell power. Crit, mana and health per stat come from the client's
  `PlayerExpectedStat`. A shield's block value is Classic's table by item level, as combat logs
  show; the item API's `shield_block` is retail's formula. **Weapon** picks what to weigh and list:
  two-handers (usual while levelling in Retribution talents; no block, Holy Shield or absorb), or
  one-handers and shields, offered as pairs to someone in a two-hander. It starts as whatever is
  worn. Mob counts, how hard elites hit and how long a mana bar should last are stated assumptions.
  Cloth and leather are left out unless asked for (cloaks aside). Weapons are scored on DPS and on
  hits a second, since Seal of Fury adds the same to every hit. Threat and Spirit's regeneration
  between casts and pulls aren't valued.

Caster weapons carry spell power or healing the item API doesn't list, and caster suffixes ("of the
Sorcerer", "of the Physician"…) lower a weapon's listed damage to 2/3 (29/39 on two-handers). Both
come from the client tables and the shares `wowsims/forever` matched to in-game tooltips (EV-0112,
0097, 0110), for every spec (`internal/upgrade/caster.go`).

Feral is pinned to its spec's test vectors. Weights stay editable on the page (kept in the
browser). Procs, use and equip effects are flagged, not valued. A new spec is a preset in
`internal/upgrade` plus its model; the page lists specs from `/api/upgrades/specs`.

Random-suffix stats are computed from the client tables (`internal/upgrade/data.go`, `go
generate`): the bonus list's share of each stat times `RandPropPoints` for the item level,
quality and the slot's column. The slot columns were solved from 663 fixed-stat items whose
Blizzard stats one column reproduces for 100% of each slot (`TestColumnsReproduceBlizzardStats`);
each loaded character's suffix gear is checked against them too. Trinkets, idols, thrown and
off-hand weapons had no samples and show a range (≈).

**Tracker** is for sets you buy piece by piece, like a Darkmoon deck or a craft's materials:

- **Start a list** from a deck (its Ace to Eight are found by name), a Leatherworking or Cooking craft
  (one craft's materials), or any item. Tick what you have, or type how many, and what you paid.
- **When to buy:** a piece is **Buy now** when it's listed at or under its usual price: the median of
  its lowest price over the last day, on whichever of Horde and Blackwater is cheaper. In a replay of
  the Beasts cards (Nov 30 – Dec 25) that beat buying the whole set at once by 10–19g on average, at
  worst costing 30g more. Pick 3 or 7 days per list instead; 7 days fell behind when the Darkmoon Faire
  pushed prices up.
- It also says when the finished item costs less than the pieces you still need.
- **Push alerts** (to `alert.url`, on unless you untick them) say when a piece you still need becomes a
  buy: one push per list and scan. A piece stays quiet for 6 hours after, unless it gets over 10%
  cheaper. For materials, at least a quarter of what's left must be cheap enough.
- Lists are kept in the database (`buy_list`), so every device sees the same ones. They're the only
  thing the web server writes, and the UI has no login: keep its port on your local network.

**Professions** says what to craft now, for Leatherworking and Cooking: buy the materials at today's
prices, craft, and list on Horde.

- **Materials**: one craft's, bought through the Horde listings now. A material nobody lists is
  crafted instead when the profession can. Vendor-only materials (Cooking's spices and Refreshing
  Spring Water, thread, salt) are costed only when someone lists them, so those recipes may show no
  cost or a stray AH price.
- **List at**: the same price as the addon's tooltip (see [In-game addon](#in-game-addon-addonahc)):
  the cheapest listing, at most 10% over what buyers usually pay, or what they usually pay when none
  is listed. **Profit now** is at that price, after the cut.
- **If it recovers**: the profit at what buyers usually pay, for a product listed over 10% under it.
- **Verdict**: **Craft** when profit now makes your minimum (1g a craft; 5s for Cooking, 1g a batch of
  20; saved per profession). **Only if you hold** when only the recovered price does. Otherwise **Not
  now**, or **Too few sales** under 3 purchases in 14 days, both hidden until you tick *Show all*.
- **Holding is a gamble.** In a replay of 281 products (Nov 25 – Dec 16), someone paid close to the
  usual price within a day of such a dip in 36% of Leatherworking's cases and 46% of Cooking's.
  Within 5 hours the cheapest listing was back near it in 19% and 16%: the current cheapest price was
  the best guess for 5 hours later. The odds on the page are these fixed numbers, and count anyone's
  sale, not whether yours would sell.
- A row expands to its materials, what buyers usually pay, break-even, the profit left after one post
  that doesn't sell (the deposit is lost; 5× on Blackwater), volume, skill levels and Blackwater's
  numbers, which never affect the verdict: crafts hardly ever sell there.
- It also shows a batch's materials against their median cost over the past 3 days (`craft.batch`, 10
  crafts; `craft.batch_by_profession`, 20 for Cooking), all bought at one moment. That says whether
  materials are cheap, not whether crafting pays. The collector prices every batch after each scan
  into `craft_history` (4 days; the first run backfills from the auction history).
- Crafts with random suffixes (Wild Leather), BoP output and no purchases in 14 days show their
  state, never a made-up profit.
- **Skill**: learn, yellow, green and grey levels; "my skill" colours rows like the trainer
  window and hides recipes you can't learn yet. Grey ones stay: the page is for profit, not skill-ups. Recipes and thresholds come from the WoW Forever client tables
  (wago.tools) checked against the Blizzard API; learn skill and source from the Warcraft Wiki's
  Forever pattern and recipe lists. Regenerate with `go generate ./internal/profession` (needs API
  credentials) after a client patch.
- Loaded once per profession and scan (a few seconds), then served from memory.

Hovering any item icon shows its in-game tooltip, from the item API, with this house's prices.

Item pages (and the hover tooltip) carry a **hold or chase** hint, judged against the item's own
7-day history on that house (`internal/report/hint.go`):

| Hint | When | Backtest, Horde (Blackwater) |
|---|---|---|
| Sell now | priced ≥1.25× its usual level | ≥1.5×: 87% (69%) fell 10%+ within 12 h; 1.25–1.5×: 68% (53%) |
| Chase it | price down 7%+ in ~3 h while listings are 1.3× usual | 59% (50%) fell another 10%+ |
| Slow | what's listed takes 3+ days of sales to clear | — (each cancel loses a deposit) |
| Hold | steady at its usual price | 71% (58%) stayed within 10% |

The odds come from about two days of history; rerun the backtest as it grows.

Plus **Browse** (every item, price history, when-to-post heatmap) and the same data as MCP
tools for Claude at `/mcp`.

One Go binary, one SQLite file, one Docker container on the NUC.

## Versions and releases

Commits follow [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) (see
`AGENTS.md`). Each push to `main` works out the next version with `scripts/next-version.sh` (`feat` →
minor, `fix` → patch, breaking → major), builds and pushes the image, then tags the commit and
publishes a GitHub release. Every image is pushed as `latest` and `sha-<commit>`; a release's
image also as `v<version>`, which you can pin with `IMAGE_TAG=v1.2.3` in the NUC's `.env`.
Pushes with nothing to release are built as `git describe` versions (`v1.2.3-4-gabc1234`).

The running build logs `ahc starting` with its version, `ahc version` prints it, and the
Collector page shows it.

## How it works

Blizzard publishes each house once an hour at a stable second past the hour (about :18:50).
In `follow` mode (the default) the collector learns that time per house and polls 15 s after
it, retrying every 30 s until the new data appears, so each update is seen within about a
minute. Polls use `If-Modified-Since`, so a check before the data changes is a free
`304 Not Modified`. Each new snapshot is diffed against the auctions that were open
before it:

| Change | Classified as | Counts toward |
|---|---|---|
| commodity quantity dropped | sold (certain) | `sold_lo` |
| vanished with ≥ 2 h left, no repost signal | sold | `sold_lo` |
| commodity vanished while cheaper units sat untouched (buys fill cheapest-first) | unsold | neither |
| vanished with time left, but reposted cheaper (gear: or at the same price) | cancelled | `sold_hi` only |
| vanished when it could have expired | expired-or-sold | `sold_hi` only |

The API shows listings, not sales, so sold figures are always a range (`est (lo–hi)`), with
`est = lo + 0.25 × ambiguous`. An auction posted and bought between two snapshots is never
seen, so fast movers are undercounted.

**Market value** is the 7-day median of each snapshot's p20: the price at which the cheapest
20% of listed units clear. It ignores both troll listings and single cheap dumps.

## Commands

```
ahc collect                 run forever on the config schedules; serves the web UI and /mcp
ahc once                    one collection cycle + today's rollup
ahc probe [-all]            check credentials and endpoints, save raw samples, print fields seen
ahc rollup [-days N]        recompute daily rows
ahc serve [-rebuild]        web UI + /mcp only; -rebuild recomputes the flips first (a db copy)
ahc health                  exit 1 if failing or stale (Docker healthcheck)
ahc replay -out x.db        rebuild a database from the raw bodies (48 h) with the current rules

ahc sell "Heavy Quiver"     when and at what price to post
ahc movers -house blackwater
ahc deals -min-discount 0.4
ahc item 4304 -days 30
ahc backtest -days 3        replay the flip planner and score it (-gold, -every, -queue, -csv,
                            -inputs stored|rebuild, -workers N)
```

Report flags: `-house horde|blackwater`, `-days N`, `-min-sold N`, `-csv`, `-limit N`.

## Local development

```sh
cp .envrc.example .envrc      # fill in BLIZZARD_CLIENT_ID / BLIZZARD_CLIENT_SECRET, then: direnv allow
go test ./...
go run ./cmd/ahc probe -config deploy/config.yaml
go run ./cmd/ahc once  -config deploy/config.yaml
go run ./cmd/ahc serve -config deploy/config.yaml   # http://localhost:4653
```

`.envrc` and `data/` are gitignored.

## Deploy on the NUC

CI (`.github/workflows/build.yml`) tests and pushes `ghcr.io/herrfennessey/ahc:latest` and
`:sha-<commit>` on every push to `main`. The NUC pulls on a timer; GitHub never reaches the NUC.

One-time setup:

```sh
sudo mkdir -p /opt/ahc/data && sudo chown -R "$USER" /opt/ahc && cd /opt/ahc
# copy deploy/compose.yaml and deploy/config.yaml here
printf 'BLIZZARD_CLIENT_ID=%s\nBLIZZARD_CLIENT_SECRET=%s\nAHC_MCP_TOKEN=%s\n' 'YOUR_ID' 'YOUR_SECRET' "$(openssl rand -hex 24)" > .env
chmod 600 .env
sudo chown 65532 data            # the image runs as distroless nonroot (uid 65532)
# The image is public, so no registry login is needed. If you make it private, log in with a
# classic PAT (read:packages only); GHCR has historically not accepted fine-grained tokens.
#   echo "$GHCR_READ_PAT" | sudo docker login ghcr.io -u herrfennessey --password-stdin
sudo cp deploy/systemd/ahc-update.* /etc/systemd/system/ && sudo systemctl enable --now ahc-update.timer
docker compose up -d
```

- **Deploy now:** `docker compose pull && docker compose up -d`. The timer does this every 15 min.
- **Roll back:** set `IMAGE_TAG=sha-<old commit>` in `.env`, then `docker compose up -d`.
- **Reports:** `docker compose exec ahc /ahc sell "Thick Leather"`.
- **Backups:** `/opt/ahc/data/backup/ahc-YYYYMMDD.db.zst` (3 kept). Add `/opt/ahc/data` to the
  NAS rsync job. To restore: `zstd -d ahc-YYYYMMDD.db.zst -o ahc.db`.

### Schedules

Schedules live in `config.yaml` and run inside the container (no host cron needed):

```yaml
schedule:
  collect: follow           # poll each house just after it publishes; or a cron expression
  nightly: "0 5 * * *"      # rollup, retention, backup (cron, Europe/Berlin)
```

The Collector page shows how many seconds after each publish the data was fetched.

**After editing `config.yaml`, run `docker compose up -d --force-recreate`, not `restart`.**
The file is mounted individually, and most editors (and `sed -i`) replace the file, which a
running container doesn't see.

A nightly run missed while the container was down is caught up on the next start.

### Health and alerts

`/data/status.json` (also shown at **Collector** in the web UI) records, per feed: the last
success, the last new data, and consecutive failures. `ahc health` and the optional push alert
fire on:

- 3 consecutive failed cycles, or
- a feed whose polls succeed but bring no new data for `stale_after` (3 h). A 304 is normal,
  but an endpoint that answers 304 forever has frozen.

The push goes to an [ntfy](https://ntfy.sh) topic (or a Home Assistant webhook, which gets the
text and ignores the headers) once when a problem starts and once when it clears; an alert the
endpoint doesn't accept is retried next cycle. On the free public ntfy.sh anyone who knows a
topic's name can read it, so pick a random one and keep it in `.env`, not in the config (this
repo is public):

```sh
echo "AHC_ALERT_URL=https://ntfy.sh/ahc-$(openssl rand -hex 16)" >> /opt/ahc/.env
grep AHC_ALERT_URL /opt/ahc/.env   # subscribe to that topic in the ntfy app
docker compose up -d               # .env is read at container start
```

Set `alert.click` to the web UI's address as your phone reaches it (e.g. `http://nuc:4653`) so
tapping an alert opens the Collector page.

#### Price resets

With `alert.resets: true` (and an alert URL), a push also says when someone dumps a busy Horde
commodity under its usual price: buy every cheap unit, relist at the price of the listings above
them. It needs all of these, right after a scan:

- the relist price is at most 2% over the item's usual one (the median of its lowest price in the
  last 3 days) and at least 10% over the dearest unit bought;
- 50 purchases in the last 24 hours, and 10 at the relist price or more in the last 12;
- at least as many units listed within 5% above the relist price as were dumped;
- they sell out within 12 hours at the pace buyers took units at the relist price or more in the last
  12 (the alert says how many hours). That, not the gold, says how much to put in: 3 items at 20g
  sell out quickly, 50g of boar meat doesn't;
- 20% return and `alert.reset_min_gold` (3g) profit if all sell, for at most 100g, so no one
  commodity takes a big share of your gold.

An item alerts at most once in 12 hours, and a scan sends at most 3. These aren't on the Flips page:
most dumps are gone by the next hourly scan, and while one is up its price is all that buyers pay, so the
planner sees a cheaper market instead. On Nov 22 - Dec 14 the rule found 16 in 519 scans, 14 of them
profitable, 3.8g each on 17g if bought at once and if 35% of the dump's own buyers would have paid the
relist price (3.0g if none would). That's few, and the 10 purchases were picked on the same weeks.
The 12-hour rule replaced "no more dumped than a day's sales at any price": on the same weeks it
dropped one of the 16, a loser, and kept the others. None of them cost over 50g, so the 100g limit is
untested.

## In-game addon (`addon/AHC`)

Hover an item in your bags and one line says what to do with it and what to list it at:

    AHC: Sell, list at 239g (none listed; buyers usually pay this)
    AHC: Sell, list at 200g (cheapest now; buyers usually pay 239g)
    AHC: Hold until 15:00 (list price now 4g99s)

with `on Blackwater` when that house nets more after its cut and deposit (never for something the
Professions page knows how to craft: crafts hardly ever sell there).

- **Where the advice comes from.** After each publish the collector works out, for every item
  with 10+ confirmed sales in 14 days on Horde or Blackwater, which of the next 48 hours are good
  to post in. For Horde commodities buying 100+ units a day, that's the hours whose Berlin 3-hour
  block usually has a lowest price within 3% of the item's best block; everything else may post
  in any hour with buyers (waiting didn't pay on Blackwater in the replay, `research/sellhold.py`,
  and wasn't scored on gear or thin items). The current hour holds when a supply surge has pushed
  the price 20% under usual. Each item also gets the latest floor, a 24 h deposit and a hold
  window (12 h + twice the median time a listing took to sell, up to 7 days). It's served as Lua
  at `/api/addon/data.lua`.
- **Flips.** The addon reads your last purchase of the item from Journalator. Past the window it says
  `Sell`. Otherwise it holds while the list price, after the cut and deposit, is under what you paid.
- **What to list at.** The cheapest listing, but at most 10% over what buyers usually pay: listings
  25%+ over it had 4% confirmed sold, against 18% near it (leatherworking, Nov 21 – Dec 16). With
  nothing listed, what buyers usually pay: an empty auction house didn't support a markup (36%
  confirmed sold at that price, 26% at 5–50% over, 10% at more than double). That's the median paid
  over 24 h (3+ purchases), else 7 days (3+), else 14 days (`few sales` under 3). An item too thin
  for sell/hold advice gets just the price, `AHC: List at …`. No price for random-suffix items (one
  id covers them all) or soulbound ones. When a vendor pays more than the list price after the cut, it
  says `AHC: Vendor it for 2g50s (list price only 50s44c)` instead. The prices are the last sync's,
  not live.
- **Only on items you hold**, and no line when the file is more than 6 hours old.
- **What to craft.** A product worth crafting gets a second line on any of its tooltips, in your bags
  or not, e.g. in the profession window: `AHC: Craft now, +3g67s a craft`,
  or `AHC: +7s a craft now, +1g04s if the price recovers`. It's the Professions page's verdict at its default
  minimum profit; no line means it isn't worth it now, or there's nothing to judge it by.
- **Holding past cost** (the list price after the cut and deposit is under what you paid) shows the
  window's end: only new prices at the next sync can change that answer.

### Live deals at the auction house

At the auction house an **AHC** tab, after Auctionator's, lists what's worth flipping right now,
most profit first: item, quantity, price, the most to pay, where and how to resell, and the profit.
The tab's label counts the bargains (`AHC (5)`), the list keeps while you use other tabs, and
clicking a row searches the item. Without Auctionator (whose LibAHTab adds the tab) a small window
shows the first ten instead.
Forever has the modern auction house without a full listing scan, so it comes in two steps:

- **Browse** (Auctionator's full scan, a shopping list, any search) shows each item's cheapest
  price and total units. Items whose cheapest is under their limit are leads, with an upper bound
  on the profit: `Thunderwood from 1g20s (limit 1g45s), resell ~1g80s on Horde, hold  up to +38g`.
- **Open the item** (or click the row) and every listing is read: the row becomes exact, filled
  cheapest first up to the cap, `Thunderwood ×40 at 1g20s (limit 1g45s), ... +38g`, or goes away.

Nothing is bought for you.

- **Where the limits come from.** After each publish the collector runs the flip planner's resale
  rules (casual style, budget ignored) for every item with 5+ certain sales, whatever is listed
  now: the resale price on the best house, the units its buyers take within the play's window
  (less what's already listed near that price), the most a unit may cost, and the planner's
  expected-profit check. The addon only compares live prices with these and shows deals making
  at least 1g (`minprofit` in the data, so it changes without an addon update). On a relist, live
  listings near the resale that the NUC didn't count shrink the cap, and a cheaper one lowers the
  resale and, in proportion, the most to pay.
- **Opening by itself.** After a full scan the addon searches up to 60 promising items one at a
  time: the leads, and what may be a ledge (below). It waits while you search, buy or post, and stops
  when the auction house closes. Buying is always your click. The status line counts along and a chat
  line sums up: `AHC: opened 23 of 23 items in 20 s: 1 ledge, 3 deals`.
- **Ledges** (Horde only): units dumped under a thick shelf at the usual price, shown as `all 200`.
  Buy every one and relist at the shelf's price; the newest listing at a price sells first. It's the
  [price reset](#price-resets) rule on the live order book, so it catches dumps that are gone before
  the next hourly scan. The NUC sends each busy item's dearest shelf (at most 2% over its usual price,
  with 10 purchases at it or more in the last 12 hours), how many units buyers took at each shelf price
  or more in the last 12 hours, and the deposit. The tab shows the hours to sell out. A ledge leaves
  the list 15 minutes after it was read, and none is shown with your own listing among the cheap ones.
- **Ledge log.** Each of these scans is saved in `AHC_LOG` (`SavedVariables/AHC.lua`, written at
  logout or `/reload`, the last 1000): items opened, seconds taken and the ledges found.
- **Which house.** A Horde auctioneer means Horde; a factionless one in Booty Bay means Blackwater.
  Anywhere else the tab says the house is unknown: `/ahc house horde|blackwater` sets it until
  you close the auction house.
- What's read piles up per house and is kept for an hour, also after closing the auction house
  (not over `/reload` or logging out): reopening it shows the list again, and the status line says
  how long ago it was read. A new read of an item replaces the old one, and a completed full scan
  drops items it no longer finds. Results the game still shows from before you opened this auction
  house are ignored. No deals when the file is more than 6 hours old.

### Your Tracker lists in the game

What your Tracker lists still need comes with every sync, so a scan in the game is judged
live: the NUC's hourly scans set the most to pay (the item's usual price, the Tracker's "Buy at or
under"), and the addon compares what the auction house shows right now with it.

- The **AHC Shopping** Auctionator shopping list, rebuilt at login and `/reload`, holds every item
  you still need. Search it, or run a full scan.
- The **AHC** tab lists them first: `Buy now`, `Wait`, `No usual price` (too little history) or
  `Not seen yet`, with the live price, the most to pay and the list it's for. The tab's count includes
  what to buy now. Items you need several of say `open item` until their listings are read; a full
  scan opens those by itself.
- Any tooltip of one says `AHC: Need 1 for Beasts Deck, buy up to 13g`.
- What's in your bags or bank counts as had, so a card you just bought drops out before you tick it
  (not while it's still in the mailbox). It isn't ticked for you on the Tracker page.
- The lists are added as the file is downloaded, so a tick reaches the game with the next sync (every
  15 minutes) and `/reload`. Muting a list's push alerts doesn't hide it here.

### Install

Addons can't use the network, so like TSM's and WeakAuras' desktop apps, `ahc` runs outside the
game and writes the NUC's data as Lua into a separate data addon, `AddOns/AHC_Data`, which the game
loads at the next `/reload` or login. The code addon, `AddOns/AHC`, is never written to by a sync.
The binary carries the addon code, so installing needs no checkout:

```sh
go install ./cmd/ahc                          # puts ahc in ~/go/bin; the sync job runs that binary
ahc addon install -url http://<nuc>:4653
```

That installs `AHC` (a copy of the code in the binary) and `AHC_Data`, syncs once, and on macOS
installs a LaunchAgent (`~/Library/LaunchAgents/com.ahc.addon-sync.plist`) that syncs at login and
every 15 minutes, logging to `~/Library/Logs/ahc-addon-sync.log`. On macOS the download goes
through `/usr/bin/curl`: from a LaunchAgent, Local Network privacy blocks the Go binary from the
NUC (`no route to host`) unless it holds the Local Network privilege, which follows the code
signature and so can't stay with an ad hoc signed binary that changes every build
([TN3179](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy));
Apple's curl isn't blocked. A sync only replaces `Data.lua` with a complete download that parses
(with `luac`, if installed), so a failed sync keeps the old data.
Restart the client fully the first time and whenever `AHC.toc` changes; `/reload` after that.

- `ahc addon sync` syncs by hand; `ahc addon uninstall` removes the LaunchAgent.
- `-link addon/AHC` (install) symlinks `AddOns/AHC` to a checkout instead of copying, for working on
  the addon; reinstall without it to go back. After `go install` of a new build, rerun
  `ahc addon install` to copy its addon code.
- `-addons DIR` for an AddOns folder elsewhere; `-url` defaults to `$AHC_URL`, then `http://nuc:4653`.
- Upgrading from the old script: `ahc addon install` replaces the `AHC` symlink and the old
  LaunchAgent (same label); a stale `addon/AHC/Data.lua` left in a checkout can be deleted.

Tests: `for f in addon/AHC/test/*_test.lua; do lua "$f"; done`, `go test ./internal/addonsync`.

## Connect Claude (MCP)

The container serves MCP over streamable HTTP at `http://<nuc>:4653/mcp` on your local
network. Set `AHC_MCP_TOKEN` so requests need `Authorization: Bearer <token>`.

```sh
claude mcp add --transport http ahc http://<nuc>:4653/mcp \
  --header "Authorization: Bearer $AHC_MCP_TOKEN"
```

Tools (all read-only): `flips` (with your gold and trading style), `sell_advice` (when to post an item),
`search_items`, `item_summary`, `movers`, `collector_status`.

## How the numbers are worked out

Descriptive statistics and one simple stochastic model, chosen for a short, noisy history:

- **Market value:** 7-day median of each scan's p20 (robust to trolls and dumps).
- **Sold per day:** a floor–ceiling range from the rules above; the estimate inside it uses an
  uncalibrated 0.25 weight on ambiguous units.
- **Sell rates by time of day:** shrunk toward the item's overall rate by empirical Bayes (so one
  lucky auction can't make a time slot look great), with an 80% Beta interval covering both
  "did it sell?" and "how many auctions?". Uses gonum.
- **Flips:** sales speed comes from daily counts of separate confirmed sales, with the single
  largest sale removed (one bulk buyer or a misread cancel can't make a market look liquid),
  and is capped by the recent purchases at or above the resale price. The expensive part,
  including the evidence (recent purchase ladders in 3% price steps, the median paid, the trend
  and the cheapest-when-posted sell rates), is computed right after each publish; your gold and
  style are applied per request.
- **Thresholds** (hold below 80% of market value, a glut at 1.4× normal supply, and similar) are
  heuristics until a few weeks of outcomes allow backtesting them.

## Storage

SQLite in WAL mode. The collector is the only writer; the web UI, CLI and MCP only read, and
readers never block the writer.

Measured churn is about **50k new auctions an hour** (~1M a day, from one Saturday-morning
hour). Steady state after about 6 months is roughly **7 GB**, plus compressed backups. Check it
against a full week of real data.

| Table | Kept | Approx. size |
|---|---|---|
| `auction` (one row per listing; closures live here) | 30 days | ~4.7 GB |
| `sale_event` (partial commodity buys only) | 30 days | < 0.3 GB |
| `item_snapshot` (per-item price per snapshot) | 30 days full, 6-hourly to 180 days | ~1.8 GB |
| `item_daily` | forever | +0.7 GB/year |
| `flip_history` (each scan's flip inputs, zstd) | `flip_history_days` (10) | ~50 MB/day, ~0.5 GB |
| Alliance auctions (view-only, tracked for its sales) | 30 days | ~4–5 GB more |

## Known gaps

- **Undocumented API:** the Forever endpoints are community-discovered and may change. `ahc probe`
  shows what the API returns now; raw bodies are kept for 48 h for reprocessing.
- **Calibration:** the 0.25 ambiguous-unit weight and the cancel heuristics still need week-1
  calibration against your own auctions (spec section 8).
- **Deposits:** the deposit rate and the AH cut are assumptions until confirmed in game.
- **Not built yet:** the farming report (`ahc farm`, using Everloot drop rates) is planned next.
