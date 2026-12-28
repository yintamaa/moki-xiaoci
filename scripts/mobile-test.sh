#!/bin/sh
# Isolated emulator test only. Never run against a user's existing device.
set -eu
cd "$(dirname "$0")/.."
[ -n "${MOKI_LOCAL_DEVICE:-}" ] || { echo "Use make test-local"; exit 1; }
export MOBILE_TEST_PLATFORM="${1:?ios or android}"
case "$MOBILE_TEST_PLATFORM" in ios|android) ;; *) exit 2 ;; esac
[ -f web/dist/index.html ] || { echo "Build web first"; exit 1; }
tmp=$(mktemp -d "${TMPDIR:-/tmp}/life-mobile.XXXXXXXX")
pid=
second=
cleanup() {
  if [ -n "$second" ]; then
    kill -TERM "$second" 2>/dev/null || true
    wait "$second" || true
  fi
  if [ -n "$pid" ]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid" || true
  fi
  # The raw readiness lines are only for the local invitation handoff below.
  if [ -f "$tmp/second.log" ]; then tail -24 "$tmp/second.log" | sed -E 's/(Simulator (receiver|secondary) ready).*/\1 [redacted]/'; fi
  if [ -f "$tmp/hub.log" ]; then tail -40 "$tmp/hub.log" | sed -E 's/(Simulator (receiver|secondary) ready).*/\1 [redacted]/'; fi
  rm -f "$tmp/mobile.test" "$tmp/hub.log" "$tmp/second.log" "$tmp/offline" "$tmp/offline.node" "$tmp/offline.list" "$tmp/offline.all" "$tmp/offline.background" "$tmp/offline.launch"
  rmdir "$tmp"
}
trap cleanup EXIT
go test -c -tags mobiletest -o "$tmp/mobile.test" ./internal/pairlink
linked=
if [ "$MOBILE_TEST_PLATFORM" = ios ] && [ "${2:-}" = --swift-only ]; then
  # The Swift protocol test reuses the first reserved invitation for
  # the executor's own workbench. No third test port or trust exception.
  linked=1
else
  MOKI_TEST_ANDROID_LAUNCH="$tmp/offline.launch" "$tmp/mobile.test" -test.v -test.run '^TestPhoneSimulator$' -test.timeout=30m >"$tmp/hub.log" 2>&1 &
  pid=$!
  for _ in $(seq 1 100); do
    if grep -q "Simulator receiver ready" "$tmp/hub.log"; then break; fi
    kill -0 "$pid" || exit 1
    sleep 0.1
  done
  grep -q "Simulator receiver ready" "$tmp/hub.log"
fi
MOKI_TEST_LINKED_PHONE="$linked" MOKI_TEST_SECOND_OFFLINE="$tmp/offline" "$tmp/mobile.test" -test.v -test.run '^TestPhoneSimulator$' -test.timeout=30m >"$tmp/second.log" 2>&1 &
second=$!
for _ in $(seq 1 100); do
  if grep -q "Simulator receiver ready" "$tmp/second.log"; then break; fi
  kill -0 "$second" || exit 1
  sleep 0.1
done
grep -q "Simulator receiver ready" "$tmp/second.log"
if [ "$MOBILE_TEST_PLATFORM" = android ] || [ -n "$linked" ]; then
  grep -q "Simulator secondary ready" "$tmp/second.log"
fi
if [ -n "$linked" ]; then
  # Ordinary tests reject every reserved loopback code. Only the two-Hub
  # integration process opts into the simulator's loopback transport.
  xcrun swift test --package-path ios --skip HubBookTests.testPairedSwitchAndRecovery
  LIFEAGENT_SIMULATOR_TEST=1 MOKI_TEST_SWITCH_DIR="$tmp" xcrun swift test --package-path ios --filter HubBookTests.testPairedSwitchAndRecovery
else
  case "$MOBILE_TEST_PLATFORM" in
    ios) sh scripts/ios-test.sh ;;
    android)
      "${PYTHON:-python3}" scripts/android-emulator-test.py "$(awk '/Simulator receiver ready/{print $NF}' "$tmp/hub.log")" \
        "$(awk '/Simulator receiver ready/{print $NF}' "$tmp/second.log")" "$tmp/offline" \
        "$(awk '/Simulator secondary ready/{print $NF}' "$tmp/second.log")" ;;
  esac
fi
# A late duplicate or a failed server-side assertion must fail the run
# even if the last reply was already rendered on the phone.
kill -TERM "$second"
wait "$second"
second=
if [ -n "$pid" ]; then
  kill -TERM "$pid"
  wait "$pid"
  pid=
  grep -q "Simulator test device paired" "$tmp/hub.log"
  grep -q "Simulator confirmed original live input exactly once" "$tmp/hub.log"
  grep -q "Simulator recovered original withdrawal after restart and kept the next message" "$tmp/hub.log"
fi
if [ "$MOBILE_TEST_PLATFORM" = android ] || [ -n "$linked" ]; then
  grep -q "Simulator secondary phone paired" "$tmp/second.log"
fi
grep -q "Simulator test device paired" "$tmp/second.log"
if [ -n "$linked" ]; then
  grep -q "Simulator confirmed original live input exactly once" "$tmp/second.log"
  grep -q "Simulator recovered original withdrawal after restart and kept the next message" "$tmp/second.log"
fi
grep -q "Simulator restarted phone reused the missing receipt" "$tmp/second.log"
grep -q "Simulator desktop and phone shared four turns" "$tmp/second.log"
