#!/usr/bin/env python3
"""Gives two attributes in the compiled manifest their real identity, because Ubuntu's aapt only knows Android 6.
Usage: manifest.py APK (changed in place)"""
import struct, sys, zipfile
REAL = {0x0101001c: 0x01010644,  # priority  -> usesPermissionFlags
        0x0101001a: 0x01010599}  # initOrder -> foregroundServiceType
NAME = "AndroidManifest.xml"
with zipfile.ZipFile(sys.argv[1]) as z: files = [(i, z.read(i)) for i in z.infolist()]
b = bytearray(next(data for i, data in files if i.filename == NAME))
at, done = 8, 0
while at < len(b):
    kind, _, size = struct.unpack_from("<HHI", b, at)
    if kind == 0x0180:  # the list of attribute identities
        for i in range(at + 8, at + size, 4):
            v = struct.unpack_from("<I", b, i)[0]
            if v in REAL: struct.pack_into("<I", b, i, REAL[v]); done += 1
    at += size
assert done == len(REAL), "the manifest is not what this expects"
with zipfile.ZipFile(sys.argv[1], "w") as z:
    for i, data in files: z.writestr(i, bytes(b) if i.filename == NAME else data, compress_type=i.compress_type)
