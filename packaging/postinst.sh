#!/bin/sh
set -e

[ "$1" = configure ] || exit 0

if ! getent passwd scribidea >/dev/null; then
	adduser --system --group --no-create-home --home /var/lib/scribidea scribidea
fi
# Cartella pronta anche per i comandi eseguiti prima dell'avvio del servizio.
install -d -m 0750 -o scribidea -g scribidea /var/lib/scribidea
# La configurazione può contenere la password del database: la leggono solo root
# e il servizio. Se il gruppo è già stato cambiato, i permessi non si toccano.
config=/etc/scribidea/config.yaml
if [ -f "$config" ] && [ "$(stat -c %G "$config")" = root ]; then
	chgrp scribidea "$config"
	chmod u=rw,g=r,o= "$config"
fi

# Rispetta la scelta di chi ha disabilitato il servizio.
deb-systemd-helper unmask scribidea.service >/dev/null || true
if deb-systemd-helper --quiet was-enabled scribidea.service; then
	deb-systemd-helper enable scribidea.service >/dev/null || true
else
	deb-systemd-helper update-state scribidea.service >/dev/null || true
fi
if [ -d /run/systemd/system ]; then
	systemctl --system daemon-reload >/dev/null || true
	if [ -n "$2" ]; then action=restart; else action=start; fi
	deb-systemd-invoke "$action" scribidea.service >/dev/null ||
		echo "ScribIdea did not start: see journalctl -u scribidea" >&2
fi

if [ -z "$2" ]; then
	cat <<'MSG'

ScribIdea is installed and uses SQLite. To use PostgreSQL or MariaDB instead,
follow the comments in /etc/scribidea/config.yaml before going on.

Create the first administrator:

  sudo -u scribidea scribidea user add <username> --admin
  sudo -u scribidea scribidea user password <username>

Then open http://127.0.0.1:8081 on this machine.
MSG
fi
