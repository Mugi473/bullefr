#!/bin/bash
# Lance l'app dans un simulateur, traduit un chapitre et récupère le résultat
set -uo pipefail; cd "$(dirname "$0")/.."; mkdir -p out/essais
RT=$(xcrun simctl list runtimes -j | python3 -c "import json,sys;r=[x for x in json.load(sys.stdin)['runtimes'] if x['isAvailable'] and x['platform']=='iOS'];print(sorted(r,key=lambda x:[int(v) for v in x['version'].split('.')])[-1]['identifier'])")
# un « PC » sur ce Mac, avec un faux Ollama, pour essayer la liaison
python3 ios/test/faux_ollama.py & python3 ios/test/faux_site.py & mkdir -p /tmp/pc/Documents; CGO_ENABLED=0 go build -o out/pc . && HOME=/tmp/pc BULLEFR_TEST_API=http://127.0.0.1:9913 out/pc > out/pc.url & sleep 25
U=$(head -1 out/pc.url); curl -sN "${U%%/\?*}/api/alive?t=${U##*=}" >/dev/null &
code() { curl -s -X POST -H "X-Token: ${U##*=}" "${U%%/\?*}/api/link" | python3 -c "import json,sys;print(json.load(sys.stdin).get('code',''))"; }
one() { local nom=$1 motif=$2 D T C
  T=$(xcrun simctl list devicetypes -j | python3 -c "import json,sys,re;l=[x['identifier'] for x in json.load(sys.stdin)['devicetypes'] if re.search(sys.argv[1],x['name'])];print(l[-1] if l else '')" "$motif"); echo "$nom : $T sur $RT"
  D=$(xcrun simctl create "essai-$nom" "$T" "$RT") || return; xcrun simctl boot "$D"; xcrun simctl bootstatus "$D" >/dev/null
  xcrun simctl install "$D" out/iphonesimulator/BulleFR.app; C=$(xcrun simctl get_app_container "$D" fr.bullefr.app data); mkdir -p "$C/Documents/Mangas/Test"; cp "ios/test/Chapter 1.cbz" "$C/Documents/Mangas/Test/"; mkdir -p "$C/Documents/essai"; cp ios/test/Essai* "$C/Documents/essai/"
  SIMCTL_CHILD_BULLE_LINK="$(code)" SIMCTL_CHILD_BULLE_TEST=1 xcrun simctl launch "$D" fr.bullefr.app
  for i in $(seq 1 100); do sleep 4; [ -f "$C/Documents/test.json" ] && break; [ "$i" = 5 ] && xcrun simctl io "$D" screenshot "out/essais/$nom-encours.png" >/dev/null 2>&1; done
  sleep 2; xcrun simctl io "$D" screenshot "out/essais/$nom.png" >/dev/null 2>&1; cat "$C/Documents/test.json" 2>/dev/null | tee "out/essais/$nom.json"; echo; find "$C/Documents" -type f | sed "s#$C/##"
  cp ~/Library/Logs/DiagnosticReports/BulleFR* out/essais/ 2>/dev/null; cp "$C"/Documents/Traduits/*/*.cbz "out/essais/$nom.cbz" 2>/dev/null
  # retour d'arrière-plan
  xcrun simctl launch "$D" com.apple.mobilesafari >/dev/null 2>&1; sleep 6; xcrun simctl launch "$D" fr.bullefr.app >/dev/null; sleep 4; xcrun simctl io "$D" screenshot "out/essais/$nom-retour.png" >/dev/null 2>&1; xcrun simctl shutdown "$D"; }
one iphone '^iPhone 14 Pro$'
one ipad '^iPad Pro .12.9-inch. .5th'
curl -s -H "X-Token: ${U##*=}" "${U%%/\?*}/api/link"; echo; pkill -f api/alive; pkill -f out/pc; pkill -f faux_ollama; pkill -f faux_site; true
