#!/usr/bin/env bash
# Live-Test: Uebersetzung gegen den laufenden Colibri-Server.
set -eu
cat > /tmp/coli-test.json <<'JSON'
{"model":"qwen4-35b-a3b-colibri","messages":[{"role":"system","content":"Antworte extrem kurz."},{"role":"user","content":"Uebersetze ins Deutsche: Good morning"}],"max_tokens":50}
JSON
curl -s -m 120 http://127.0.0.1:8000/v1/chat/completions \
  -H "Content-Type: application/json" -d @/tmp/coli-test.json | head -c 800
echo