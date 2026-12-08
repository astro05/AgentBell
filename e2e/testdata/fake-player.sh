#!/bin/sh
# A fake Sound player for the e2e tests on Linux and macOS. A test copies it onto PATH under a
# player's name (pw-play, afplay, …). It records its name and its last argument, the Sound's
# file, and then fails if the test asked it to: for every Sound (FAKE_PLAYER_FAILS=all) or for
# the one named (FAKE_PLAYER_FAILS=bell).
for last; do :; done
echo "${0##*/} $last" >> "$FAKE_PLAYER_RECORD"
case "$FAKE_PLAYER_FAILS" in
"") exit 0 ;;
all) exit 1 ;;
esac
case "$last" in
*/"$FAKE_PLAYER_FAILS"-*) exit 1 ;;
esac
exit 0
