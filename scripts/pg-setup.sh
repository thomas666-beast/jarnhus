#!/bin/sh
# usage: pg-setup.sh LISTEN_IP ALLOWED_CIDR DBNAME DBUSER
# Runs once. Reads the role password from /root/db-password.
set -eu
export PATH=/sbin:/bin:/usr/sbin:/usr/bin:/usr/local/sbin:/usr/local/bin
listen="$1"; allow="$2"; dbname="$3"; dbuser="$4"

service postgresql oneinitdb
data=$(ls -d /var/db/postgres/data* 2>/dev/null | head -n 1)
[ -n "$data" ] || { echo "initdb did not create a data directory" >&2; exit 1; }

printf "listen_addresses = '127.0.0.1,%s'\n" "$listen" >> "$data/postgresql.conf"
printf 'host %s %s %s scram-sha-256\n' "$dbname" "$dbuser" "$allow" >> "$data/pg_hba.conf"

service postgresql onestart

pass=$(cat /root/db-password)
su -m postgres -c "psql -v ON_ERROR_STOP=1 \
  -c \"CREATE ROLE $dbuser LOGIN PASSWORD '$pass'\" \
  -c \"CREATE DATABASE $dbname OWNER $dbuser\""
