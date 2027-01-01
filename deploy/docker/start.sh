#!/bin/sh
# Starts Trapcat in its container. The first time it writes a config, and it
# downloads the lists once a day.
set -eu
umask 077
[ -e "$TRAPCAT_CONFIG" ] || trapcat setup --use "${TRAPCAT_USE:-app}" --listen 0.0.0.0:8787 --data /data
(while true; do
	trapcat lists update || true
	sleep 86400
done) &
exec trapcat run
