#!/bin/sh
# A fake Sound player for the e2e tests on Linux and macOS. A test copies it onto PATH under a
# player's name (pw-play, afplay, …). It records its name and its last argument, the Sound's
# file, and then fails if the test asked it to: for every Sound (FAKE_PLAYER_FAILS=all) or for
# the one named (FAKE_PLAYER_FAILS=bell). It can also hang (below).
for last; do :; done
echo "${0##*/} $last" >> "$FAKE_PLAYER_RECORD"
# FAKE_PLAYER_HANGS=<folder>: the player and a child it starts both hang. Each keeps rewriting a
# heartbeat file in the folder (player, child), so a test can tell whether they are alive; they
# end on their own after about 30 s. (PATH holds only the fake players, hence /bin/sleep.)
if [ -n "$FAKE_PLAYER_HANGS" ]; then
	beat() {
		n=0
		while [ "$n" -lt 1500 ]; do
			n=$((n + 1))
			echo "$n" > "$FAKE_PLAYER_HANGS/$1"
			/bin/sleep 0.02 || exit 1
		done
	}
	beat child &
	beat player
fi
case "$FAKE_PLAYER_FAILS" in
"") exit 0 ;;
all) exit 1 ;;
esac
case "$last" in
*/"$FAKE_PLAYER_FAILS"-*) exit 1 ;;
esac
exit 0
