#!/bin/sh
if [ -f "$(dirname "$0")/.restarted" ]; then
	echo "ok"
else
	echo "check failed: cache service is not running (see README)"
	exit 1
fi
