"""Draws the three app icons once, as SVG previews and Android vector drawables (108-unit adaptive icon canvas)."""
import math, os
def poly(pts): return "M" + "L".join(f"{x:.2f},{y:.2f}" for x, y in pts) + "Z"
C = (54, 51.5)
# Geode: a speech bubble cut from stone. The same nine corners shrink inwards, slightly out of step, like mineral growth.
ANG = [-104, -62, -20, 18, 58, 97, 131, 176, 217]
def ring(rs, dx=0, dy=0): return [(C[0] + dx + r * math.cos(math.radians(a)), C[1] + dy + r * math.sin(math.radians(a))) for a, r in zip(ANG, rs)]
outer = ring([26, 27, 26.5, 27.5, 25.5, 25, 27, 27, 27.5])
i = 6  # the corner that stretches into the tail
outer[i] = (31.5, 81.5)
geode = [(outer, 0), (ring([19.5, 21.5, 20, 21.5, 19, 19.5, 20, 20.5, 21]), 1), (ring([13.5, 14, 14.5, 14, 13, 12.5, 14.5, 13, 14.5], .6, .3), 2), (ring([6.5, 8, 7, 7.5, 7, 6, 7.5, 7, 7], .8, -.4), 3)]
# Pebble: one smooth stone with folded bands running through it.
def band(y, amp, ph): return [(26 + t * 56 / 40, y + amp * math.sin(ph + t / 40 * 4.4) + t * .1) for t in range(41)]
peb = "M60,25C76,26.5 83,40 80.5,55C78,72 64,83.5 48,82.5C33,81.5 25.5,70 28,55C31,37 44,23.5 60,25Z"
def between(a, b): return poly(a + b[::-1])
b1, b2, b3, b4 = band(41, 4.5, .4), band(49.5, 5.5, .7), band(60, 5, 1.1), band(67, 3.6, 1.5)
bottom = [(26, 92), (82, 92)]
# Overlap: two people, nothing in between.
def tile(x, y, s, q): return f"M{x+q},{y}h{s-2*q}a{q},{q} 0 0,1 {q},{q}v{s-2*q}a{q},{q} 0 0,1 {-q},{q}h{-(s-2*q)}a{q},{q} 0 0,1 {-q},{-q}v{-(s-2*q)}a{q},{q} 0 0,1 {q},{-q}Z"
def lens(x, y, w, q): return f"M{x},{y}h{w-q}a{q},{q} 0 0,1 {q},{q}v{w-q}h{-(w-q)}a{q},{q} 0 0,1 {-q},{-q}Z"
ICONS = {
 "geode": ("#3A1022", [(poly(p), c) for (p, _), c in zip(geode, ["#B8344A", "#FF7E5F", "#FFC08A", "#FFF3E2"])], None),
 "pebble": ("#2440C8", [(peb, "#F3F6FC"), (between(b1, b2), "#F2A93B"), (between(b3, b4), "#8FB0FF"), (between(b4, bottom), "#14206B")], peb),
 "overlap": ("#FFD90F", [(tile(29, 29, 32, 9), "#17120A"), (tile(47, 47, 32, 9), "#E5006D"), (lens(47, 47, 14, 0.01), "#FFF8D6")], None),
}
if __name__ == "__main__":
    res = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "res")
    os.makedirs(res + "/drawable", exist_ok=True); os.makedirs(res + "/mipmap-anydpi-v26", exist_ok=True); os.makedirs("out", exist_ok=True)
    N = 'xmlns:android="http://schemas.android.com/apk/res/android"'; H = '<?xml version="1.0" encoding="utf-8"?>\n'
    def vec(paths, clip, size=108, vp=108, off=0):
        body = "".join(f'    <path android:fillColor="{c}" android:pathData="{d}" />\n' for d, c in paths)
        if clip: body = f'    <group>\n    <clip-path android:pathData="{clip}" />\n{body}    </group>\n'
        if off: body = f'    <group android:translateX="{-off}" android:translateY="{-off}">\n{body}    </group>\n'
        return H + f'<vector {N}\n    android:width="{size}dp" android:height="{size}dp" android:viewportWidth="{vp}" android:viewportHeight="{vp}">\n{body}</vector>\n'
    for n, (bg, paths, clip) in ICONS.items():
        svg = "".join(f'<path d="{d}" fill="{c}"/>' for d, c in paths)
        if clip: svg = f'<clipPath id="{n}c"><path d="{clip}"/></clipPath><g clip-path="url(#{n}c)">{svg}</g>'
        open(f"out/{n}.svg", "w").write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="18 18 72 72"><rect x="0" y="0" width="108" height="108" fill="{bg}"/>{svg}</svg>')
        open(f"out/{n}-mark.svg", "w").write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="24 22 60 62">{svg}</svg>')
        open(f"{res}/drawable/{n}_fg.xml", "w").write(vec(paths, clip))
        open(f"{res}/drawable/{n}_bg.xml", "w").write(H + f'<shape {N}><solid android:color="{bg}" /></shape>\n')
        open(f"{res}/mipmap-anydpi-v26/{n}.xml", "w").write(H + f'<adaptive-icon {N}>\n    <background android:drawable="@drawable/{n}_bg" />\n    <foreground android:drawable="@drawable/{n}_fg" />\n    <monochrome android:drawable="@drawable/mark" />\n</adaptive-icon>\n')
    # Single-colour mark for notifications and themed icons: crust, gap, core.
    mono = poly(outer) + poly(geode[1][0][::-1]) + poly(geode[2][0])
    open(f"{res}/drawable/mark.xml", "w").write(vec([(mono, "#FFFFFFFF")], None))
    open(f"{res}/drawable/notify.xml", "w").write(vec([(mono, "#FFFFFFFF")], None, 24, 64, 22))
    open("out/mono.svg", "w").write(f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="22 22 64 64"><path d="{mono}" fill="#222"/></svg>')
