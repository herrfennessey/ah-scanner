"""Which cards of a set to buy now: each one at or under its own median lowest price
over the last -hours. 24 follows the climb into a Darkmoon Faire; 168 is cheaper in a flat market.

    python3 research/setbuy.py                   # Beasts Deck, live Horde prices from the NUC
    python3 research/setbuy.py -have ace,four    # leave out the ones you own
"""
import argparse, json, statistics, time, urllib.request

CARDS = {'ace': 19227, 'two': 19230, 'three': 19231, 'four': 19232, 'five': 19233, 'six': 19234, 'seven': 19235, 'eight': 19236}
DECK = 19228


def get(url, path):
    with urllib.request.urlopen(url + path, timeout=15) as r:
        return json.load(r)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('-url', default='http://nuc:4653'); ap.add_argument('-have', default='')
    ap.add_argument('-hours', type=float, default=24)
    o = ap.parse_args()
    have = {x.strip().lower() for x in o.have.split(',') if x.strip()}
    if have - set(CARDS): ap.error(f'unknown cards: {", ".join(sorted(have - set(CARDS)))}')
    now = usual = 0; ready = []

    def look(i):
        pts = [p for p in get(o.url, f'/api/item/{i}/history?house=horde&days=7')['points'] if p['t'] > time.time() - o.hours * 3600 and p.get('min')]
        listed = get(o.url, f'/api/item/{i}/book?house=horde')['listed']
        return listed[0]['p'] / 1e4 if listed else None, statistics.median(p['min'] for p in pts) / 1e4, max(p['t'] for p in pts)
    print(f'{"card":6} {"now":>7} {"buy at":>7}')
    for c, i in CARDS.items():
        if c in have: continue
        p, m, t = look(i); usual += m; now += p or 0
        buy = p is not None and p <= m
        if buy: ready.append(c)
        print(f'{c:6} {p or float("nan"):7.2f} {m:7.2f}  {"BUY" if buy else "wait"}')
    d, dm, t = look(DECK)
    print(f'\nstill needed: {now:.1f}g now, {usual:.1f}g at the buy prices. Buy now: {", ".join(ready) or "none"}')
    print(f'deck: {d}g cheapest listing ({o.hours:g} h median {dm:.1f}g). Scan {(time.time() - t) / 60:.0f} min old')


if __name__ == '__main__': main()
