#!/usr/bin/env python3
"""The list that AltStore and SideStore read on an iPhone, so that they offer new versions of Strata.  Usage: altstore.py IPA"""
import datetime, json, os, plistlib, re, sys, zipfile
with zipfile.ZipFile(sys.argv[1]) as z:
    info = plistlib.loads(z.read(next(n for n in z.namelist() if re.fullmatch(r"Payload/[^/]+\.app/Info\.plist", n))))
HERE = "https://github.com/TheGhettoBirdTTV/Stratus"
version = info["CFBundleShortVersionString"]
print(json.dumps({
    "name": "Strata", "identifier": "app.strata.source", "news": [],
    "apps": [{
        "name": "Strata", "bundleIdentifier": info["CFBundleIdentifier"], "developerName": "TheGhettoBirdTTV",
        "localizedDescription": "Encrypted messages, calls, tasks and money between people, with no server.",
        "iconURL": "https://raw.githubusercontent.com/TheGhettoBirdTTV/Stratus/main/desktop/icons/icon.png",
        "versions": [{
            "version": version, "buildVersion": info["CFBundleVersion"], "date": datetime.date.today().isoformat(), "minOSVersion": info["MinimumOSVersion"],
            "downloadURL": f"{HERE}/releases/download/v{version}/Strata-ios-unsigned.ipa", "size": os.path.getsize(sys.argv[1])}],
        "appPermissions": {"entitlements": [], "privacy": {k: v for k, v in info.items() if k.endswith("UsageDescription")}}}]}, indent=1))
