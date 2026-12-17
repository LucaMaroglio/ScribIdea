#!/bin/sh
set -e

if [ -d /run/systemd/system ]; then
	systemctl --system daemon-reload >/dev/null || true
fi
if [ "$1" = purge ]; then
	if command -v deb-systemd-helper >/dev/null; then
		deb-systemd-helper purge scribidea.service >/dev/null || true
	fi
	# Le note non si cancellano con il pacchetto.
	if [ -d /var/lib/scribidea ]; then
		echo "The notes in /var/lib/scribidea have been kept: remove the folder by hand if you do not need them."
	fi
fi
