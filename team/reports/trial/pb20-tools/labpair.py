"""Paired analysis of league LAB_GAME lines. usage: labpair.py A_logs... [-- B_logs...]  (A = spice arm, B = baseline arm)"""
import json,sys,math,statistics as st,collections
def load(files):
    out={}
    for f in files:
        for l in open(f):
            i=l.find('LAB_GAME ')
            if i<0: continue
            d=json.loads(l[i+9:])
            out[d['seed']]=d
    return out
def us(d):
    hs=[h for h in d['h'] if '~field' not in h['s']]
    # us = the lineup strategy: from the replay string
    rep=d['replay']; lu=rep.split('--lineup=')[1].split(' ')[0]
    u=[h for h in d['h'] if h['s']==lu.split('@')[0] or h['s']==lu]
    return u[0]
def ci(x): return 1.96*st.stdev(x)/math.sqrt(len(x)) if len(x)>1 else 0
args=sys.argv[1:]
if '--' in args:
    k=args.index('--'); A=load(args[:k]); B=load(args[k+1:])
else: A=load(args); B={}
sc=[];rk=[];gap=[];win=0;dnq=0;st_=[];beat=collections.Counter();rh=collections.Counter()
for s,d in sorted(A.items()):
    u=us(d); others=[h for h in d['h'] if h is not u]
    best=max(others,key=lambda h:h['sc'])
    sc.append(u['sc']); rk.append(u['r']); gap.append(u['sc']-best['sc']); rh[u['r']]+=1
    st_.append(u['st']); dnq+= u['st']==0
    if u['r']==1: win+=1
    else:
        w=min(d['h'],key=lambda h:h['r']); beat[w['s'].split('~')[0]]+=1
n=len(sc)
print(f"games {n}: score {st.mean(sc):,.0f} ± {ci(sc):,.0f}; rank {st.mean(rk):.2f} (median {st.median(rk)}); P(1st) {win/n:.1%}; top3 {sum(r<=3 for r in rk)/n:.1%}; DNQ {dnq}; stores {st.mean(st_):.2f}")
print(f"  us - best rival: {st.mean(gap):+,.0f} ± {ci(gap):,.0f}")
print("  ranks:", ' '.join(f"{k}:{rh[k]}" for k in sorted(rh)))
print("  winners when not 1st:", ', '.join(f"{k} {v}" for k,v in beat.most_common()))
if B:
    common=sorted(set(A)&set(B)); diff=[us(A[s])['sc']-us(B[s])['sc'] for s in common]
    bm=st.mean(us(B[s])['sc'] for s in common)
    print(f"  paired vs baseline ({len(common)} games): {st.mean(diff):+,.0f} ± {ci(diff):,.0f} ({st.mean(diff)/bm:+.1%}); baseline mean {bm:,.0f}")
