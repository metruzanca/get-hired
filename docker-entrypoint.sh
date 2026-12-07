#!/bin/sh
set -eu

# Railway does not mount volumes for pre-deploy commands, so import a database
# staged at /data/import.db before the app opens the live database.
if [ -f /data/import.db ]; then
  echo "importing /data/import.db into /data/get-hired.db"
  rm -f /data/get-hired.db /data/get-hired.db-wal /data/get-hired.db-shm
  mv /data/import.db /data/get-hired.db
fi

exec "$@"
