#!/usr/bin/env python3
"""Render an ANSI terminal snapshot to PNG (via HTML + macOS QuickLook) for visual review."""
import re, sys, html, subprocess, os, tempfile
BASIC = {30:'#1e1e1e',31:'#e5534b',32:'#57ab5a',33:'#c69026',34:'#539bf5',35:'#b083f0',36:'#39c5cf',37:'#adbac7',
         90:'#636e7b',91:'#ff938a',92:'#6bc46d',93:'#daaa3f',94:'#6cb6ff',95:'#dcbdfb',96:'#56d4dd',97:'#cdd9e5'}
def c256(n):
    if n < 16: return list(BASIC.values())[n % 16]
    if n < 232:
        n -= 16; r, g, b = n // 36, (n // 6) % 6, n % 6; f = lambda v: 0 if v == 0 else 55 + v * 40
        return '#%02x%02x%02x' % (f(r), f(g), f(b))
    v = 8 + (n - 232) * 10; return '#%02x%02x%02x' % (v, v, v)
def render(text, bg='#0d1117', fg='#cdd9e5'):
    out, st = [], {'fg': None, 'bg': None, 'b': False, 'i': False, 'u': False, 'f': False}
    def span(s):
        if not s: return ''
        css = []
        if st['fg']: css.append('color:' + st['fg'])
        if st['bg']: css.append('background:' + st['bg'])
        if st['b']: css.append('font-weight:bold')
        if st['i']: css.append('font-style:italic')
        if st['u']: css.append('text-decoration:underline')
        if st['f']: css.append('opacity:0.6')
        return '<span style="%s">%s</span>' % (';'.join(css), html.escape(s)) if css else html.escape(s)
    for part in re.split(r'(\x1b\[[0-9;:?]*[A-Za-z])', text):
        m = re.fullmatch(r'\x1b\[([0-9;:]*)m', part or '')
        if not m:
            if part and not part.startswith('\x1b'): out.append(span(part))
            continue
        ps = [int(x) if x.isdigit() else 0 for x in re.split('[;:]', m.group(1) or '0')]; i = 0
        while i < len(ps):
            p = ps[i]
            if p == 0: st.update(fg=None, bg=None, b=False, i=False, u=False, f=False)
            elif p == 1: st['b'] = True
            elif p == 2: st['f'] = True
            elif p == 3: st['i'] = True
            elif p == 4: st['u'] = True
            elif p in (22,): st['b'] = st['f'] = False
            elif p == 23: st['i'] = False
            elif p == 24: st['u'] = False
            elif p == 39: st['fg'] = None
            elif p == 49: st['bg'] = None
            elif p in BASIC: st['fg'] = BASIC[p]
            elif 40 <= p <= 47 or 100 <= p <= 107: st['bg'] = BASIC[p - 10]
            elif p in (38, 48) and i + 1 < len(ps):
                key = 'fg' if p == 38 else 'bg'
                if ps[i+1] == 2 and i + 4 < len(ps): st[key] = '#%02x%02x%02x' % tuple(ps[i+2:i+5]); i += 4
                elif ps[i+1] == 5 and i + 2 < len(ps): st[key] = c256(ps[i+2]); i += 2
            i += 1
    body = ''.join(out)
    return ('<html><head><meta charset="utf-8"></head><body style="margin:0;background:%s"><pre style="margin:0;padding:18px;background:%s;color:%s;'
            'font:15px/1.25 Menlo,monospace">%s</pre></body></html>') % (bg, bg, fg, body)
if __name__ == '__main__':
    src, dst = sys.argv[1], sys.argv[2]; light = len(sys.argv) > 3 and sys.argv[3] == 'light'
    h = render(open(src, encoding='utf-8', errors='replace').read(), *(('#ffffff', '#1f2328') if light else ()))
    d = tempfile.mkdtemp(); hp = os.path.join(d, os.path.basename(dst).rsplit('.', 1)[0] + '.html'); open(hp, 'w').write(h)
    subprocess.run(['qlmanage', '-t', '-s 1400', '-o', d, hp], capture_output=True)
    os.replace(hp + '.png', dst); print(dst)
