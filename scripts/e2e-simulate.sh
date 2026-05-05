#!/usr/bin/env bash
# E2E automated test via /debug/simulate — no Feishu WS dependency.
# Usage: ./scripts/e2e-simulate.sh [host]
#   host defaults to 127.0.0.1:18082

set -euo pipefail
HOST="${1:-127.0.0.1:18082}"
BASE="http://$HOST/debug/simulate"
PASS=0
FAIL=0

check() {
    local name="$1" text="$2" expected="$3"
    local resp
    resp=$(curl -sfX POST "$BASE" -d "{\"text\":\"$text\"}" 2>/dev/null) || true
    if echo "$resp" | grep -q "$expected"; then
        echo "  ✅ $name"
        ((PASS++)) || true
    else
        echo "  ❌ $name"
        echo "     expected: $expected"
        echo "     got:      $(echo "$resp" | head -c 200)"
        ((FAIL++)) || true
    fi
}

echo "Gateway E2E ($BASE)"
echo "===================="

# 1. /gw list returns session list card
check "list"   "/gw list"          "会话列表"

# 2. Plain text forwards to OpenClaw
check "forward" "你好"              '"reply"'

# 3. /gw search returns results
check "search"  "/gw search 天气"   '"reply"'

# 4. Non-Gateway command passes through to OpenClaw
check "passthru" "/help"           '"reply"'

# 5. Unknown text handled gracefully
check "unknown"  "/foobar"         '"reply"'

echo "===================="
echo "$PASS passed, $FAIL failed"

# 6. All responses must be valid JSON (no error in Gateway layer)
echo ""
echo "JSON validity check:"
for text in "/gw list" "你好" "/gw search 天气" "/help" "/foobar"; do
    resp=$(curl -sfX POST "$BASE" -d "{\"text\":\"$text\"}" 2>/dev/null) || true
    if echo "$resp" | python3 -c "import sys,json; json.load(sys.stdin)" 2>/dev/null; then
        echo "  ✅ '$text' → valid JSON"
    else
        echo "  ❌ '$text' → invalid JSON"
        ((FAIL++)) || true
    fi
done

[ "$FAIL" -eq 0 ] && echo "" && echo "🎉 ALL PASS" && exit 0
echo "" && echo "💥 $FAIL FAILURES" && exit 1
