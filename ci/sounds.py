"""Makes every notification sound and ringtone from scratch: python3 ci/sounds.py assets/ui. Needs numpy. All of it is
original, so there is nothing to license. Ringtones are cut to loop without a gap."""
import sys, wave
import numpy as np
RATE = 22050
rng = np.random.default_rng(7)
A4 = 440.0
NOTES = {n: i for i, n in enumerate("C C# D D# E F F# G G# A A# B".split())}
def hz(n): return A4 * 2 ** ((NOTES[n[:-1]] - 9) / 12 + int(n[-1]) - 4)
def t(s): return np.arange(int(s * RATE)) / RATE
def tone(f, s, parts, decay, attack=.003):
    """parts: (multiple, loudness, how much faster it fades)"""
    x = t(s); y = sum(a * np.sin(2 * np.pi * f * m * x) * np.exp(-x * decay * k) for m, a, k in parts if f * m < RATE * .46)
    return y * np.minimum(1, x / attack) * np.minimum(1, (s - x) / .02)
BELL = [(1, 1, 1), (2.01, .5, 1.6), (2.76, .35, 2.4), (5.4, .18, 4)]
MARIMBA = [(1, 1, 1), (3.93, .35, 4), (9.2, .1, 9)]
GLASS = [(1, 1, 1), (2.32, .4, 1.5), (4.25, .2, 2.5), (6.63, .1, 4)]
SOFT = [(1, 1, 1), (2, .25, 1.3), (3, .08, 2)]
PLUCK = [(k, 1 / k ** 1.3, .7 + .35 * k) for k in range(1, 12)]
REED = [(1, 1, 1), (2, .5, 1), (3, .35, 1), (4, .2, 1), (5, .12, 1)]
def mix(length, items, loop=False):
    n = int(length * RATE); y = np.zeros(n)
    for at, x, loud in items:
        i = int(at * RATE)
        for k in range(0, len(x), n):   # what rings past the end of a loop goes on at its start
            part = x[k:k + n]; room = n - i
            y[i:i + min(room, len(part))] += loud * part[:room]
            if len(part) > room and loop: y[:len(part) - room] += loud * part[room:]
            if not loop: break
    return y
def echo(y, gap, keep, times, loop):
    out = y.copy()
    for k in range(1, times + 1):
        d = int(gap * k * RATE)
        out += keep ** k * (np.roll(y, d) if loop else np.concatenate([np.zeros(d), y])[:len(y)])
    return out
def sweep(a, b, s, decay):
    x = t(s); f = a * (b / a) ** (x / s)
    return np.sin(2 * np.pi * np.cumsum(f) / RATE) * np.exp(-x * decay) * np.minimum(1, x / .004)
def seq(names, step, voice, decay, s, loud=1.0): return [(i * step, tone(hz(n), s, voice, decay), loud) for i, n in enumerate(names) if n != "-"]

S = {
    "tone-pebble": (mix(.45, [(0, tone(620, .3, MARIMBA, 22), 1), (.09, tone(930, .35, MARIMBA, 20), .8)]), False),
    "tone-drip": (echo(mix(.8, [(0, sweep(520, 1500, .09, 14), 1), (.16, sweep(640, 1900, .08, 16), .7)]), .13, .35, 3, False), False),
    "tone-chime": (mix(1.5, seq(["E5", "B5"], .13, BELL, 4.5, 1.35)), False),
    "tone-glint": (mix(1.1, seq(["A6", "E7", "C#7"], .06, GLASS, 8, .9, .8)), False),
    "tone-hollow": (mix(.6, [(0, tone(290, .5, [(1, 1, 1), (2.7, .3, 5)], 13), 1), (.12, tone(390, .45, [(1, 1, 1), (2.7, .3, 5)], 13), .9)]), False),
    "tone-harp": (mix(1.3, seq(["C5", "E5", "G5", "C6"], .055, PLUCK, 4.5, 1.1, .8)), False),
    "tone-owl": (mix(.8, [(0, tone(392, .22, SOFT, 5, .04), 1), (.27, tone(330, .42, SOFT, 4.5, .05), 1)]), False),
    "tone-spark": (mix(.5, [(i * .045, tone(hz(n), .2, SOFT, 18), 1) for i, n in enumerate(["G5", "D6", "G6", "B6"])]), False),
    "ring-geode": (echo(mix(4.0, seq("E5 G#5 B5 E6 - B5 G#5 - F#5 A5 C#6 F#6 - C#6 A5 -".split(), .25, BELL, 3.2, 1.6, .7), True), .375, .3, 2, True), True),
    "ring-marimba": (mix(3.6, seq("C5 G5 E5 C6 G5 E5 D5 A5 F5 D6 A5 F5 E5 G5 C6 E6 C6 G5 G5 B5 D6 - - -".split(), .15, MARIMBA, 9, .5), True), True),
    "ring-lantern": (mix(4.8, seq("A4 C5 E5 A5 - E5 C5 E5 F4 A4 C5 F5 - C5 G4 B4 D5 G5 - D5 B4 D5 - -".split(), .2, PLUCK, 3, 1.4, .8), True), True),
    "ring-tide": (mix(5.0, [(i * 1.25 + k * .02, tone(hz(n), 1.6, SOFT, 1.6, .22), .6) for i, c in enumerate([["D4", "A4", "F#5"], ["B3", "F#4", "D5"], ["G4", "B4", "D5"], ["A4", "C#5", "E5"]]) for k, n in enumerate(c)] +
                  [(i * 1.25 + .62, tone(hz(n), .9, GLASS, 4), .35) for i, n in enumerate(["A5", "F#5", "B5", "E6"])], True), True),
    "ring-musicbox": (mix(4.5, seq("G5 C6 E6 D6 C6 E6 G6 E6 F6 D6 B5 D6 C6 - G5 - - -".split(), .25, GLASS, 5, 1.0, .8), True), True),
    "ring-classic": (mix(3.6, [(o + i * .04, tone(f, .3, BELL, 14), .8) for o in (0, .5) for i in range(9) for f in ((1180,) if i % 2 else (940,))], True), True),
    "ring-pulse": (mix(2.4, [(i * .3, tone(hz(n), .24, REED, 9, .01), .8) for i, n in enumerate(["A4", "A4", "E5", "A4", "G4", "G4", "D5", "-"]) if n != "-"], True), True),
    "ring-owl": (mix(4.0, [(o + a, tone(f, s, SOFT, d, .05), 1) for o, up in ((0, 1), (1.35, 1.122)) for a, f, s, d in ((0, 392 * up, .22, 5), (.28, 392 * up, .16, 6), (.5, 330 * up, .55, 3.6))], True), True),
}
for name, (y, loop) in S.items():
    # The same loudness to the ear for all of them, judged where the ear hears best, and never clipped.
    f = np.fft.rfft(y); w = np.fft.rfftfreq(len(y), 1 / RATE); f *= (w / 700) ** 1.0 / (1 + (w / 700) ** 1.0)
    heard = np.fft.irfft(f, len(y)); win = int(.1 * RATE); e = np.sqrt(np.convolve(heard ** 2, np.ones(win) / win, "same").max())
    y = y / e * .16; y = np.tanh(y * 1.05) / np.tanh(1.05) if np.abs(y).max() > .95 else y
    if not loop: y[-int(.02 * RATE):] *= np.linspace(1, 0, int(.02 * RATE))
    with wave.open(f"{sys.argv[1]}/{name}.wav", "wb") as o:
        o.setnchannels(1); o.setsampwidth(2); o.setframerate(RATE); o.writeframes((np.clip(y, -1, 1) * 32000 + rng.uniform(-.5, .5, len(y))).astype("<i2").tobytes())
    print(f"{name:15} {len(y) / RATE:.2f}s peak {np.abs(y).max():.2f} edge {abs(y[0] - y[-1]):.3f}")
