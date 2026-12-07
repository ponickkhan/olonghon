#!/bin/sh
set -eu
# The entrypoint runs this only when initializing a new volume.
psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" --set ON_ERROR_STOP=1 <<'SQL'
\getenv app_password OLONGHON_APP_PASSWORD
CREATE ROLE olonghon LOGIN PASSWORD :'app_password';
GRANT CONNECT, CREATE ON DATABASE olonghon TO olonghon;
SQL
