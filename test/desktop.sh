#!/bin/bash
# Two copies of the desktop app from this folder, on a private Tor network.  Usage: desktop.sh SHOTS [test-ai.mjs]
# Bluetooth is a stand-in (fake-ble.js), or with RADIO=path/to/strata-ble the real one, on adapters hci0 and hci1.
cd "$(dirname "$0")/.."; T=$(mktemp -d /tmp/tn.XXXX); python3 test/tornet.py "$T" "$(command -v tor)" & N=$!; trap 'kill $N' EXIT
while [ ! -f "$T/client.conf" ]; do sleep .3; done
export STRATA_AIR=$T/air STRATA_DEV=$(T=$T TOR=$(command -v tor) python3 -c "import json,os;T=os.environ['T'];B=[b for b in (os.path.abspath('desktop/bin'),os.path.abspath('desktop/bin/linux-'+{'x86_64':'x64','aarch64':'arm64'}[os.uname().machine])) if os.path.exists(b+'/strata-core')][-1];print(json.dumps(dict(bin=B,master='11'*32,ble=os.environ.get('RADIO') or os.path.abspath('test/fake-ble.js'),offline=T+'/offline',tor=os.environ['TOR'],torConfig=open(T+'/client.conf').read())))")
cd desktop && xvfb-run -a node "${2:-test.mjs}" "$1"
