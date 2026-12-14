"""Unit checks for craftbook.build. Run: research/.venv/bin/python research/craftbook_unit.py"""
import os, sqlite3, sys, tempfile
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from craftbook import build

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


def make_db(path):
    db = sqlite3.connect(path)
    db.executescript(open(f'{ROOT}/internal/store/schema.sql').read())
    for i, t in enumerate((1000, 4600, 8200)):
        db.execute("insert into snapshot (house_id, kind, fetched_at, last_modified, body_sha256) values (113,'commodity',?,?,?)", (t + 5, t, f's{i}'))
    # A: 10 units at 5c, still open (last_seen only written on change); 3 bought at 4600
    db.execute("insert into auction (house_id, kind, auction_id, item_id, unit_price, qty_first, qty_last, first_seen, last_seen) values (113,'commodity',1,8170,5,10,7,1000,4600)")
    db.execute("insert into sale_event values (113,'commodity',1,8170,'',4600,'sold',3,5)")
    # B: 4 units at 6c, gone after the second scan
    db.execute("insert into auction (house_id, kind, auction_id, item_id, unit_price, qty_first, qty_last, first_seen, last_seen, closed_at, outcome) values (113,'commodity',2,8170,6,4,4,1000,4600,8200,'sold')")
    db.commit(); db.close()


def test_book():
    with tempfile.TemporaryDirectory() as d:
        p = f'{d}/t.db'; make_db(p)
        r = build(f'file:{p}?mode=ro', {8170, 999}, 113)
    T, b = r['T'], r['book']
    assert list(T) == [1000, 4600, 8200], T
    at = b[b.t == 4600].set_index('aid')
    assert bool(at.at[1, 'next_up']) and not bool(at.at[2, 'next_up']), at
    assert at.at[1, 'qty'] == 7, at
    assert not b[b.t == 8200].next_up.any(), b[b.t == 8200]
    assert 2 not in set(b[b.t == 8200].aid)
    assert 999 in r['vendor_only'] and 8170 not in r['vendor_only']


test_book()
print('ok')
