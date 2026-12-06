"""Card #160: realised price / cheapest drill per tenth of the game, per house and family, from an admin export (untrusted: read as CSV). usage: python3 -I curves.py EXPORT_DIR"""
import csv,sys,collections
X=sys.argv[1]
db=X+'/db/'
names={r['ID']:r['NAME'] for r in csv.DictReader(open(db+'teams.csv'))}
owner={r['ID']:names.get(r['OWNER_ID'],'') for r in csv.DictReader(open(db+'stores.csv'))}
sup=[int(float(r.get('PRICE_PER_UNIT') or r.get('PRICE'))) for r in csv.DictReader(open(db+'suppliers.csv'))]
ch=min(sup)
rev=collections.defaultdict(lambda:[0]*10); n=collections.defaultdict(lambda:[0]*10)
fam=lambda h: 'diana' if h.startswith('Diana') else 'stefan' if h.startswith('Stefan') else ('greek' if not h.isascii() else h)
for s in csv.DictReader(open(db+'sales.csv')):
    k=int(s['ITEMS_SOLD']); 
    if not k: continue
    t=int(s['TICK']); b=min((t-1)//50,9); h=owner.get(s['STORE_ID'],'')
    for key in (h, 'F:'+fam(h), 'ALL'):
        rev[key][b]+=int(float(s['REVENUE'])); n[key][b]+=k
print('cheapest',ch)
for key in sorted(rev):
    print(f"{key:14s}", ' '.join(f"{rev[key][i]/n[key][i]/ch:.3f}" if n[key][i] else '  -  ' for i in range(10)), ' | ', ' '.join(f"{rev[key][i]/n[key][i]:.1f}" if n[key][i] else '-' for i in range(10)))
