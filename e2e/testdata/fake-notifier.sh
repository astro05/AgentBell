#!/bin/sh
# A fake notifier for the e2e tests on Linux and macOS. A test copies it onto PATH under a
# notifier's name (notify-send, osascript). It records its name and its last two arguments, the
# notification's title and body, as one line with tabs between them, and then fails if the test
# asked it to (FAKE_NOTIFIER_FAILS=all). It can also hang (below).
title=
body=
for arg; do
	title=$body
	body=$arg
done
printf '%s\t%s\t%s\n' "${0##*/}" "$title" "$body" >> "$FAKE_NOTIFIER_RECORD"
# FAKE_NOTIFIER_HANGS=<folder>: the notifier and a child it starts both hang. Each keeps rewriting
# a heartbeat file in the folder (notifier, child), so a test can tell whether they are alive;
# they end on their own after about 30 s. (PATH holds only the fake programs, hence /bin/sleep.)
if [ -n "$FAKE_NOTIFIER_HANGS" ]; then
	beat() {
		n=0
		while [ "$n" -lt 1500 ]; do
			n=$((n + 1))
			echo "$n" > "$FAKE_NOTIFIER_HANGS/$1"
			/bin/sleep 0.02 || exit 1
		done
	}
	beat child &
	beat notifier
fi
if [ -n "$FAKE_NOTIFIER_FAILS" ]; then
	exit 1
fi
exit 0
