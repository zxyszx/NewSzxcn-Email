#!/bin/sh
# The API writes SQLite as root; Postfix needs read access, including WAL files.
set -eu
database="${LANQIN_DB_PATH:-/data/lanqin.db}"
directory="$(dirname "$database")"
mkdir -p "$directory"
# Setgid makes replacement WAL/SHM files inherit the mail service group.
chgrp postfix "$directory"
chmod g+x,g+s "$directory"
for file in "$database" "$database-wal" "$database-shm"; do
  if [ -f "$file" ]; then
    chgrp postfix "$file"
    chmod 0640 "$file"
  fi
done
