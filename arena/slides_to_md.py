"""Slides HTML -> English markdown:  python3 arena/slides_to_md.py spicerush/docs/slides-competitors.html > docs/slides-en.md"""
import sys, re
from html.parser import HTMLParser
VOID={'br','img','hr','meta','link','input','source','path','circle','rect','line','ellipse','polygon','polyline','use','stop'}
BLOCK={'p','div','h1','h2','h3','h4','li','section','tr','text','title','figcaption','aside'}
class P(HTMLParser):
    def __init__(s):
        super().__init__(); s.stack=[]; s.slides=[]; s.cur=None; s.skip=0
    def handle_starttag(s,t,a):
        a=dict(a)
        if t in VOID: 
            if t=='br': s.emit('\n')
            return
        lang=a.get('lang'); en=s.stack[-1][1] if s.stack else None
        if lang: en=lang
        s.stack.append((t,en))
        if t=='section': s.cur=[]; s.slides.append(s.cur)
        if t in ('script','style'): s.skip+=1
        if t in BLOCK: s.emit('\n')
        if t in ('h1','h2'): s.emit('## ' if t=='h1' else '### ')
    def handle_endtag(s,t):
        if t in VOID: return
        while s.stack:
            tt,_=s.stack.pop()
            if tt in ('script','style'): s.skip-=1
            if tt==t: break
        if t in BLOCK: s.emit('\n')
    def emit(s,x):
        if s.cur is not None: s.cur.append(x)
    def handle_data(s,d):
        if s.skip or s.cur is None or not s.stack: return
        if s.stack[-1][1]=='ro': return
        s.emit(d)
p=P(); p.feed(open(sys.argv[1],encoding='utf-8').read())
out=['# The Spice Rush — competitor slides (English text)\n',
 'Text of `spicerush/docs/slides-competitors.html` (the organizers\' Friday kickoff deck, HackITall 2026), English only,',
 'one section per slide, including the speaker notes and diagram labels. Open the HTML in a browser for the visuals.\n']
n=0
for sl in p.slides:
    t=''.join(sl)
    t=re.sub(r'[ \t ]+',' ',t); t=re.sub(r' *\n *','\n',t); t=re.sub(r'\n{3,}','\n\n',t).strip()
    if not t: continue
    n+=1
    t=re.sub(r'^(#+ )?(\d\d) / 31','',t).strip()
    out.append(f'\n---\n\n<!-- slide {n} -->\n{t}\n')
text='\n'.join(out)
text=re.sub(r'(?m)^#+ *\n','',text)
text=re.sub(r'\n{3,}','\n\n',text)
print(text)
